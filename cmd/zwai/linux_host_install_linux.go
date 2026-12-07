package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/hostrecovery"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/unix"
)

const linuxHostInstallCommand = "host-install"

func linuxHostInstallUsage(text string) string {
	return strings.Replace(text, "  zwai tui", "  zwai host-install [--data-dir DIR] [--addr HOST:PORT] [--yes]\n        enable the systemd service for paired phone updates\n\n  zwai tui", 1)
}

func runLinuxHostInstall(command string, args []string, stdout, stderr io.Writer) error {
	if command == "_linux-install-host" {
		return installLinuxHostAsAdmin(args, stdout, stderr)
	}
	if command == "_linux-retire-host" {
		if len(args) != 2 {
			return usageError{"the Linux service handoff requires its data directory"}
		}
		return retireStandaloneLinuxHost(args[0], args[1])
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("data-dir", "", "data directory")
	addr := flags.String("addr", "", "fixed listen address inherited from the host configuration by default")
	yes := flags.Bool("yes", false, "confirm systemd setup and restart if an engine is running")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return usageError{err.Error()}
	}
	if flags.NArg() != 0 {
		return usageError{"host-install does not accept positional arguments"}
	}
	path, err := linuxHostInstallCandidate(*dir)
	if err != nil {
		return err
	}
	if !*yes {
		if !linuxInstallTerminal(os.Stdin) {
			return usageError{"confirm in a terminal or run host-install --yes"}
		}
		if accepted, _ := confirmLinuxHostInstall(os.Stdin, stderr, nil); !accepted {
			return nil
		}
	}
	return enableLinuxHostAt(path, *addr, stdout, stderr)
}

func linuxHostInstallCandidate(dir string) (string, error) {
	if linuxArchiveBuild != "1" {
		return "", errors.New("host-install requires an official Linux release build")
	}
	if os.Geteuid() == 0 {
		return "", errors.New("run host-install as the user who owns the data; it requests sudo when needed")
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return "", errors.New("paired phone installation requires a running systemd system manager")
	}
	if err := hostrecovery.CheckDataKernelSupport(); err != nil {
		return "", err
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return "", fmt.Errorf("find sudo for system service authorization: %w", err)
	}
	path, err := dataPathForHostRecovery(dir)
	if err != nil {
		return "", err
	}
	if !hostrecovery.Managed(path) && lease.Busy(path) {
		if err := checkLinuxInstallPIDFD(); err != nil {
			return "", err
		}
	}
	// A fresh startup will initialize its data directory through config.Load
	// only after approval. An existing directory can be checked read-only.
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	return path, hostrecovery.CheckDataSupport(path)
}

func offerLinuxHostInstall(dir, addr string, mock bool, stop <-chan os.Signal) bool {
	if mock {
		return false
	}
	path, err := linuxHostInstallCandidate(dir)
	if err != nil || hostrecovery.Managed(path) {
		return false
	}
	if !linuxInstallTerminal(os.Stdin) {
		fmt.Fprintf(os.Stderr, "To enable paired phone updates, run zwai host-install --data-dir %s", shellLinuxInstallArg(path))
		if addr != "" {
			fmt.Fprintf(os.Stderr, " --addr %s", shellLinuxInstallArg(addr))
		}
		fmt.Fprintln(os.Stderr)
		return false
	}
	accepted, stopped := confirmLinuxHostInstall(os.Stdin, os.Stderr, stop)
	if accepted {
		if err := enableLinuxHostAt(path, addr, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintf(os.Stderr, "Could not enable paired phone updates: %v\n", err)
		}
	}
	return stopped
}

func linuxInstallTerminal(file *os.File) bool {
	_, err := unix.IoctlGetTermios(int(file.Fd()), unix.TCGETS)
	return err == nil
}

func confirmLinuxHostInstall(input *os.File, output io.Writer, stop <-chan os.Signal) (accepted, stopped bool) {
	fmt.Fprint(output, "Enable paired phone updates? This installs a systemd boot service with sudo and restarts any running engine after saving its progress. [y/N] ")
	poll := []unix.PollFd{{Fd: int32(input.Fd()), Events: unix.POLLIN}}
	for {
		select {
		case <-stop:
			return false, true
		default:
		}
		count, err := unix.Poll(poll, 100)
		if errors.Is(err, unix.EINTR) || (err == nil && count == 0) {
			continue
		}
		if err != nil || poll[0].Revents&unix.POLLIN == 0 {
			return false, false
		}
		line, err := bufio.NewReader(input).ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		return err == nil && (answer == "y" || answer == "yes"), false
	}
}

func shellLinuxInstallArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func enableLinuxHostAt(dir, addr string, stdout, stderr io.Writer) error {
	if rec, managed, _ := discoverSupervisedEngine(dir, false); managed && rec.Startup == "ready" {
		fmt.Fprintf(stdout, "The Linux host is already supervised at %s.\n", rec.URL)
		return nil
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if err := hostrecovery.CheckDataSupport(dir); err != nil {
		return err
	}
	if addr == "" {
		addr = cfg.Server.Addr
	}
	if err := validateLinuxHostInstallAddress(addr); err != nil {
		return err
	}
	if !hostrecovery.Managed(dir) {
		var current string
		if lease.Busy(dir) {
			if err := checkLinuxInstallPIDFD(); err != nil {
				return err
			}
			record, err := lease.Discover(dir, false)
			if err != nil {
				return fmt.Errorf("identify the running Linux engine: %w", err)
			}
			current = record.URL
		}
		if err := preflightLinuxInstallListener(addr, current); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := hostrecovery.ImageAt(exe, version); err != nil {
		return fmt.Errorf("validate the permanent Linux service executable: %w", err)
	}
	if _, err := linuxHostUnit(os.Geteuid(), exe, dir, addr, false); err != nil {
		return err
	}
	cmd := exec.Command("sudo", "--", exe, "_linux-install-host", dir, addr)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("set up the Linux host service: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), engineBootWait)
	defer cancel()
	record, err := waitLinuxInstalledHost(ctx, dir, linuxHostUnitName(os.Geteuid(), dir))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Paired phone updates enabled. The Linux host is ready at %s.\n", record.URL)
	return nil
}

func validateLinuxHostInstallAddress(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	n, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || n < 1 || n > 65535 {
		return errors.New("host-install requires a fixed listen port; specify --addr HOST:PORT")
	}
	return nil
}

func linuxHostUnitName(uid int, dir string) string {
	digest := sha256.Sum256([]byte(strconv.Itoa(uid) + "\x00" + dir))
	return fmt.Sprintf("zwai-host-%x.service", digest[:10])
}

func linuxHostUnit(uid int, exe, dir, addr string, legacy bool) (string, error) {
	arguments := []string{exe, "host-supervise", "--unit", linuxHostUnitName(uid, dir), "--data-dir", dir, "--addr", addr}
	for i, arg := range arguments {
		if strings.ContainsFunc(arg, unicode.IsControl) {
			return "", errors.New("the Linux service cannot use control characters in its executable, data path or address")
		}
		arg = strings.ReplaceAll(arg, "%", "%%")
		// Systemd expands variables in arguments. The executable path
		// receives specifier expansion only.
		if i != 0 {
			arg = strings.ReplaceAll(arg, "$", "$$")
		}
		arguments[i] = strconv.Quote(arg)
	}
	header := fmt.Sprintf("[Unit]\nDescription=ZWAI Linux host\nAfter=network.target\nStartLimitIntervalSec=0\n\n[Service]\nType=exec\nUser=%d\nExecStart=", uid)
	if legacy {
		header = legacyLinuxHostUnitHeader(uid)
	}
	return header + strings.Join(arguments, " ") + linuxHostUnitFooter, nil
}

func waitLinuxInstalledHost(ctx context.Context, dir, unit string) (lease.Record, error) {
	legacy, err := linuxLegacyServiceManager(func(args ...string) (string, error) {
		return linuxSystemctl(ctx, args...)
	})
	if err != nil {
		return lease.Record{}, err
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	var bootErr error
	for {
		rec, err := lease.DiscoverContext(ctx, dir, false)
		if err == nil && rec.Startup == "ready" && hostrecovery.Managed(dir) {
			owner, err := linuxUnitOwner(ctx, unit)
			if err == nil && linuxProcessParent(rec.PID) == owner {
				if !legacy {
					return rec, nil
				}
				if err := verifyBootOwner(ctx, unit, owner); err == nil {
					return rec, nil
				} else if ctx.Err() == nil {
					bootErr = err
				}
			}
		}
		select {
		case <-ctx.Done():
			return lease.Record{}, fmt.Errorf("%s is registered but its engine is not ready; inspect it with systemctl status %s: %w", unit, unit, errors.Join(ctx.Err(), bootErr))
		case <-ticker.C:
		}
	}
}
