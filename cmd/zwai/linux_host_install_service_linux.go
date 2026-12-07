package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/hostrecovery"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/unix"
)

const linuxSystemUnitDir = "/etc/systemd/system"

func installLinuxHostAsAdmin(args []string, stdout, stderr io.Writer) error {
	uid, err := strconv.ParseInt(os.Getenv("SUDO_UID"), 10, 32)
	if linuxArchiveBuild != "1" || os.Geteuid() != 0 || err != nil || uid <= 0 || len(args) != 2 {
		return errors.New("run zwai host-install as the data owner to authorize the system service")
	}
	dir, addr := args[0], args[1]
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New("the Linux host service requires a canonical data directory")
	}
	if err := validateLinuxHostInstallAddress(addr); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	legacy, err := linuxLegacyServiceManager(runLinuxSystemctl)
	if err != nil {
		return err
	}
	body, err := linuxHostUnit(int(uid), exe, dir, addr, legacy)
	if err != nil {
		return err
	}
	retire, err := linuxInstallRetireProcess(int(uid), exe, dir, addr)
	if err != nil {
		return err
	}
	retire.Stdout, retire.Stderr = stdout, stderr
	unit := linuxHostUnitName(int(uid), dir)
	path := filepath.Join(linuxSystemUnitDir, unit)
	guard, err := lockLinuxServiceInstall(unit)
	if err != nil {
		return err
	}
	defer guard.Close()
	return registerLinuxHostService(path, body, hostrecovery.Managed(dir), retire.Run, runLinuxSystemctl, verifyLinuxServiceFile)
}

func linuxInstallRetireProcess(uid int, exe, dir, addr string) (*exec.Cmd, error) {
	account, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return nil, err
	}
	gid, err := strconv.ParseUint(account.Gid, 10, 32)
	if err != nil {
		return nil, err
	}
	groups, err := account.GroupIds()
	if err != nil {
		return nil, err
	}
	ids := make([]uint32, 0, len(groups))
	for _, group := range groups {
		id, err := strconv.ParseUint(group, 10, 32)
		if err != nil {
			return nil, err
		}
		ids = append(ids, uint32(id))
	}
	// The administrative process only manages systemd. Open user-owned data
	// and contact the old engine after dropping root and its environment.
	cmd := exec.Command(exe, "_linux-retire-host", dir, addr)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: ids}}
	cmd.Env = []string{"HOME=" + account.HomeDir, "USER=" + account.Username, "LOGNAME=" + account.Username}
	return cmd, nil
}

func lockLinuxServiceInstall(unit string) (*os.File, error) {
	fd, err := unix.Open(filepath.Join(linuxSystemUnitDir, "."+unit+".lock"), unix.O_CREAT|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), unit)
	fi, err := f.Stat()
	if err == nil && (!fi.Mode().IsRegular() || !ownedLinuxFile(fi) || fi.Mode().Perm() != 0o600) {
		err = errors.New("the Linux service installation lock is not private")
	}
	if err == nil {
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock Linux service installation: %w", err)
	}
	return f, nil
}

func runLinuxSystemctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return linuxSystemctl(ctx, args...)
}

func linuxSystemctl(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", linuxSystemctlArgs(args)...)
	// Both the installer and the unprivileged engine query the real system
	// manager. Caller-provided DBus addresses cannot establish boot ownership.
	cmd.Env = []string{"LANG=C"}
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("systemctl %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func verifyLinuxServiceFile(path string) error {
	const analyzer = "/usr/bin/systemd-analyze"
	if _, err := os.Stat(analyzer); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, analyzer, "verify", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("verify the Linux host service: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// The file is generated and published atomically before enabling it at boot.
// Once enabled, keep it through failures so that a stopped engine has an
// independent recovery path and a subsequent invocation can retry the start.
func registerLinuxHostService(path, body string, managed bool, retire func() error, systemctl func(...string) (string, error), verify func(string) error) error {
	unit := filepath.Base(path)
	status, err := systemctl("show", "--property=FragmentPath,DropInPaths", unit)
	if err != nil {
		return err
	}
	fields := linuxUnitFields(status)
	if fragment := fields["FragmentPath"]; fields["DropInPaths"] != "" || (fragment != "" && fragment != path) {
		return fmt.Errorf("a different service already owns %s", unit)
	}
	created, err := writeLinuxHostUnit(path, body, managed)
	if err != nil {
		return err
	}
	if err := verify(path); err != nil {
		if created {
			return errors.Join(err, os.Remove(path), syncLinuxDir(filepath.Dir(path)))
		}
		return err
	}
	if _, err = systemctl("daemon-reload"); err == nil {
		_, err = systemctl("enable", unit)
	}
	if err != nil {
		if !created {
			return err
		}
		_, disableErr := systemctl("disable", unit)
		removeErr := os.Remove(path)
		syncErr := syncLinuxDir(filepath.Dir(path))
		_, reloadErr := systemctl("daemon-reload")
		return errors.Join(err, disableErr, removeErr, syncErr, reloadErr)
	}
	if !managed {
		if err := retire(); err != nil {
			return fmt.Errorf("%s is registered; the running engine could not be handed over: %w", unit, err)
		}
	}
	if _, err := systemctl("start", unit); err != nil {
		return fmt.Errorf("%s is registered; retry host-install to start it: %w", unit, err)
	}
	return nil
}

func writeLinuxHostUnit(path, body string, managed bool) (bool, error) {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 || !ownedLinuxFile(info) || info.Size() != int64(len(body)) {
			return false, errors.New("the existing systemd unit is not the generated host service")
		}
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, []byte(body)) {
			return false, errors.Join(errors.New("the existing systemd unit differs from this host installation"), err)
		}
		return false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if managed {
		return false, errors.New("this data directory already belongs to another host supervisor")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".zwai-host-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	_, writeErr := io.WriteString(file, body)
	if err := errors.Join(writeErr, file.Chmod(0o644), file.Sync(), file.Close()); err != nil {
		return false, err
	}
	if err := os.Link(file.Name(), path); err != nil {
		return false, err
	}
	if err := syncLinuxDir(filepath.Dir(path)); err != nil {
		return false, errors.Join(err, os.Remove(path))
	}
	return true, nil
}

func linuxUnitFields(status string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(status, "\n") {
		name, value, ok := strings.Cut(line, "=")
		if ok {
			fields[name] = value
		}
	}
	return fields
}

func linuxUnitOwner(ctx context.Context, unit string) (int, error) {
	status, err := linuxSystemctl(ctx, "show", "--property=MainPID,ActiveState,UnitFileState", unit)
	if err != nil {
		return 0, err
	}
	fields := linuxUnitFields(status)
	pid, err := strconv.Atoi(fields["MainPID"])
	if err != nil || pid < 2 || fields["ActiveState"] != "active" || fields["UnitFileState"] != "enabled" {
		return 0, errors.New("systemd has not started the enabled Linux host service")
	}
	return pid, nil
}

func linuxProcessParent(pid int) int {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if value, ok := strings.CutPrefix(line, "PPid:"); ok {
			parent, _ := strconv.Atoi(strings.TrimSpace(value))
			return parent
		}
	}
	return 0
}

func retireStandaloneLinuxHost(dir, addr string) error {
	if linuxArchiveBuild != "1" || os.Geteuid() == 0 {
		return errors.New("the Linux host handoff must run as the owner of the data")
	}
	if err := hostrecovery.CheckDataSupport(dir); err != nil {
		return err
	}
	if lease.Busy(dir) {
		if err := checkLinuxInstallPIDFD(); err != nil {
			return err
		}
	}
	if err := verifyLinuxInstalledUnit(dir, addr); err != nil {
		return err
	}
	if lease.Busy(dir) {
		ctx, cancel := context.WithTimeout(context.Background(), restartBudget)
		defer cancel()
		rec, err := lease.DiscoverContext(ctx, dir, false)
		if err != nil {
			return fmt.Errorf("identify the running Linux engine: %w", err)
		}
		if err := preflightLinuxInstallListener(addr, rec.URL); err != nil {
			return err
		}
		if err := checkpointStandaloneLinuxHost(ctx, rec); err != nil {
			return err
		}
	} else if err := preflightLinuxInstallListener(addr, ""); err != nil {
		return err
	}
	return hostrecovery.AdoptStandalone(dir, func() error {
		if lease.Busy(dir) {
			return errors.New("another engine owns the data; wait before retrying host-install")
		}
		return nil
	})
}

func preflightLinuxInstallListener(addr, oldURL string) error {
	next, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return fmt.Errorf("resolve the host service address: %w", err)
	}
	if oldURL != "" {
		old, err := url.Parse(oldURL)
		if err != nil {
			return err
		}
		current, err := net.ResolveTCPAddr("tcp", old.Host)
		if err != nil {
			return err
		}
		// The live engine still owns its endpoint until it checkpoints
		// and exits. A different endpoint should already be bindable.
		if next.Port == current.Port &&
			(len(next.IP) == 0 || next.IP.IsUnspecified() || (next.IP.Equal(current.IP) && next.Zone == current.Zone)) {
			return nil
		}
	}
	listener, err := net.ListenTCP("tcp", next)
	if err != nil {
		return fmt.Errorf("cannot reserve the host service address: %w", err)
	}
	return listener.Close()
}

func verifyLinuxInstalledUnit(dir, addr string) error {
	uid := os.Geteuid()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	legacy, err := linuxLegacyServiceManager(runLinuxSystemctl)
	if err != nil {
		return err
	}
	body, err := linuxHostUnit(uid, exe, dir, addr, legacy)
	if err != nil {
		return err
	}
	unit := linuxHostUnitName(uid, dir)
	path := filepath.Join(linuxSystemUnitDir, unit)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 || info.Size() != int64(len(body)) {
		return errors.New("the Linux host handoff requires its installed root-owned service")
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, []byte(body)) {
		return errors.Join(errors.New("the Linux host service does not match this installation"), err)
	}
	status, err := runLinuxSystemctl("show", "--property=FragmentPath,UnitFileState,DropInPaths", unit)
	if err != nil {
		return err
	}
	fields := linuxUnitFields(status)
	if fields["FragmentPath"] != path || fields["UnitFileState"] != "enabled" || fields["DropInPaths"] != "" {
		return errors.New("the Linux host handoff requires its enabled system service")
	}
	return nil
}

func checkLinuxInstallPIDFD() error {
	fd, err := unix.PidfdOpen(os.Getpid(), 0)
	if err == nil {
		defer unix.Close(fd)
		err = unix.PidfdSendSignal(fd, 0, nil, 0)
	}
	if err != nil {
		return fmt.Errorf("cannot hand off a running engine on this host: stop it through its current launcher, then rerun host-install: %w", err)
	}
	return nil
}

func checkpointStandaloneLinuxHost(ctx context.Context, rec lease.Record) error {
	fd, err := unix.PidfdOpen(rec.PID, 0)
	if err != nil {
		return fmt.Errorf("open the running engine process: %w", err)
	}
	defer unix.Close(fd)
	proc := fmt.Sprintf("/proc/%d", rec.PID)
	info, err := os.Stat(proc)
	if err != nil || !ownedLinuxFile(info) {
		return errors.Join(errors.New("the running engine must belong to the service user"), err)
	}
	var executable unix.Stat_t
	if err := unix.Stat(filepath.Join(proc, "exe"), &executable); err != nil || rec.Dev == 0 || rec.Ino == 0 ||
		uint64(executable.Dev) != rec.Dev || executable.Ino != rec.Ino {
		return errors.Join(errors.New("the running engine executable does not match its lease"), err)
	}
	handoff, cancel := context.WithTimeout(ctx, handoffBudget)
	legacy, err := requestEngineHandoff(handoff, rec.URL)
	cancel()
	if err != nil {
		return err
	}
	if legacy {
		return errors.New("the running engine cannot save a handoff; stop it before installing the host service")
	}
	if err := unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("stop the checkpointed engine: %w", err)
	}
	deadline, _ := ctx.Deadline()
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for time.Until(deadline) > 0 {
		n, err := unix.Poll(poll, int(time.Until(deadline).Milliseconds()))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n > 0 && poll[0].Revents&unix.POLLIN != 0 {
			return nil
		}
	}
	return errors.New("the checkpointed engine has not exited")
}
