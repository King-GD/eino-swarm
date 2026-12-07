package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const linuxHostUnitFooter = "\nRestart=always\nRestartSec=2s\nKillMode=control-group\n\n[Install]\nWantedBy=multi-user.target\n"

func legacyLinuxHostUnitHeader(uid int) string {
	return fmt.Sprintf("[Unit]\nDescription=ZWAI Linux host\nAfter=local-fs.target network.target\n\n[Service]\nType=simple\nStartLimitInterval=0\nUser=%d\nExecStart=", uid)
}

func linuxSystemctlArgs(args []string) []string {
	command := []string{"--system", "--no-pager"}
	for _, arg := range args {
		if properties, ok := strings.CutPrefix(arg, "--property="); ok {
			for _, property := range strings.Split(properties, ",") {
				command = append(command, "--property="+property)
			}
		} else {
			command = append(command, arg)
		}
	}
	return command
}

func linuxLegacyServiceManager(systemctl func(...string) (string, error)) (bool, error) {
	status, err := systemctl("show", "--property=Version")
	if err != nil {
		return false, err
	}
	version := linuxUnitFields(status)["Version"]
	if i := strings.IndexFunc(version, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		version = version[:i]
	}
	if version == "" {
		return false, errors.New("the systemd system manager did not report a version")
	}
	return version == "219", nil
}

func verifyBootOwner(parent context.Context, unit string, pid int) error {
	if pid < 2 || unit == "" || unit[0] == '-' || filepath.Base(unit) != unit || !strings.HasSuffix(unit, ".service") {
		return errors.New("the protected host needs an enabled systemd system service")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	systemctl := func(args ...string) (string, error) { return linuxSystemctl(ctx, args...) }
	return checkLinuxBootOwner(unit, pid, os.Getenv("INVOCATION_ID"), systemctl, verifyLegacyLinuxBoot)
}

func checkLinuxBootOwner(unit string, pid int, invocation string, systemctl func(...string) (string, error), legacyProof func(string, int, string) error) error {
	legacy := false
	if invocation == "" {
		var err error
		legacy, err = linuxLegacyServiceManager(systemctl)
		if err != nil {
			return err
		}
	}
	properties := "MainPID,Restart,UnitFileState,KillMode"
	if legacy {
		// Unrecognized properties make systemctl 219 exit nonzero even when
		// all the recognized fields were read.
		properties += ",ActiveState,Type,ControlGroup,FragmentPath,DropInPaths,NeedDaemonReload"
	} else {
		properties += ",InvocationID,StartLimitIntervalUSec"
	}
	status, err := systemctl("show", "--property="+properties, unit)
	if err != nil {
		return fmt.Errorf("read boot service definition: %w", err)
	}
	fields := linuxUnitFields(status)
	if fields["MainPID"] != strconv.Itoa(pid) || fields["UnitFileState"] != "enabled" ||
		fields["Restart"] != "always" || fields["KillMode"] != "control-group" {
		return errors.New("the active service must be enabled with Restart=always and KillMode=control-group")
	}
	if !legacy {
		if len(invocation) == 32 && fields["InvocationID"] == invocation && fields["StartLimitIntervalUSec"] == "0" {
			return nil
		}
		return errors.New("the system service invocation or effective restart limit does not match")
	}
	if fields["Type"] != "simple" || fields["ActiveState"] != "active" ||
		fields["FragmentPath"] != filepath.Join(linuxSystemUnitDir, unit) ||
		fields["DropInPaths"] != "" || fields["NeedDaemonReload"] != "no" ||
		fields["ControlGroup"] != "/system.slice/"+unit {
		return errors.New("systemd 219 must be running the enabled, generated ZWAI boot service without overrides")
	}
	return legacyProof(fields["FragmentPath"], pid, fields["ControlGroup"])
}

func verifyLegacyLinuxBoot(path string, pid int, group string) error {
	if linuxProcessParent(pid) != 1 {
		return errors.New("systemd is not the direct parent of the host supervisor")
	}
	current, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return err
	}
	if !linuxProcessMatchesServiceGroup(string(current), group) {
		return errors.New("the host supervisor is outside its systemd control group")
	}
	commandLine, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return err
	}
	// Version 219 does not publish the rate limit. Verify the root-owned
	// loaded fragment against the exact command of the process it started.
	expected, err := legacyUnitForProcess(path, os.Geteuid(), string(commandLine))
	if err != nil {
		return err
	}
	return verifyLegacyUnitFile(path, expected)
}

func verifyLegacyUnitFile(path, expected string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o644 || info.Size() != int64(len(expected)) {
		return errors.New("the legacy system service fragment must be a root-owned file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(len(expected))+1))
	if err != nil {
		return err
	}
	if string(raw) != expected {
		return errors.New("the legacy system service fragment does not match the generated ZWAI service")
	}
	return nil
}

func linuxProcessMatchesServiceGroup(cgroups, group string) bool {
	for _, entry := range strings.Split(cgroups, "\n") {
		fields := strings.SplitN(entry, ":", 3)
		if len(fields) == 3 && fields[1] == "name=systemd" && fields[2] == group {
			return true
		}
	}
	return false
}

func legacyUnitForProcess(path string, uid int, raw string) (string, error) {
	command, terminated := strings.CutSuffix(raw, "\x00")
	args := strings.Split(command, "\x00")
	if !terminated || len(args) != 8 || !filepath.IsAbs(args[0]) || args[1] != "host-supervise" ||
		args[2] != "--unit" || args[3] != filepath.Base(path) || args[4] != "--data-dir" ||
		!filepath.IsAbs(args[5]) || args[3] != linuxHostUnitName(uid, args[5]) || args[6] != "--addr" {
		return "", errors.New("the systemd 219 service did not start the generated ZWAI command")
	}
	if err := validateLinuxHostInstallAddress(args[7]); err != nil {
		return "", err
	}
	return linuxHostUnit(uid, args[0], args[5], args[7], true)
}
