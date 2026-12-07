package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestBootOwnerAdmitsOnlyTheGeneratedServiceOnSystemd219(t *testing.T) {
	const unit = "zwai-host-example.service"
	const invocation = "12345678901234567890123456789012"
	const baseline = "MainPID=1234\nRestart=always\nUnitFileState=enabled\nKillMode=control-group\nActiveState=active\nType=simple\n" +
		"FragmentPath=/etc/systemd/system/" + unit + "\nNeedDaemonReload=no\nControlGroup=/system.slice/" + unit + "\n"
	for _, tc := range []struct {
		name, status, version, env string
		proof                      error
		wantProof, wantOK          bool
	}{
		{name: "legacy service", status: baseline, version: "219", wantProof: true, wantOK: true},
		{name: "legacy packaged version", status: baseline, version: "219-78.el7", wantProof: true, wantOK: true},
		{name: "legacy outside service cgroup", status: baseline, version: "219", proof: errors.New("wrong cgroup"), wantProof: true},
		{name: "modern service", status: baseline + "InvocationID=" + invocation + "\nStartLimitIntervalUSec=0\n", version: "257", env: invocation, wantOK: true},
		{name: "foreign invocation", status: baseline + "InvocationID=" + invocation + "\nStartLimitIntervalUSec=0\n", version: "257", env: strings.Repeat("a", 32)},
		{name: "no legacy fallback for modern manager", status: baseline, version: "257"},
		{name: "unknown manager version", status: baseline, version: ""},
		{name: "legacy local override", status: baseline + "DropInPaths=/etc/systemd/system/x.conf\n", version: "219"},
		{name: "legacy stale loaded unit", status: strings.Replace(baseline, "NeedDaemonReload=no", "NeedDaemonReload=yes", 1), version: "219"},
		{name: "legacy wrong pid", status: strings.Replace(baseline, "MainPID=1234", "MainPID=1235", 1), version: "219"},
		{name: "legacy wrong unit cgroup", status: strings.Replace(baseline, "/system.slice/", "/user.slice/", 1), version: "219"},
		{name: "legacy wrong loaded fragment", status: strings.Replace(baseline, "/etc/systemd/system/", "/run/systemd/system/", 1), version: "219"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var proof bool
			systemctl := func(args ...string) (string, error) {
				if strings.Join(args, " ") == "show --property=Version" {
					return "Version=" + tc.version, nil
				}
				if args[0] != "show" || args[len(args)-1] != unit {
					t.Fatalf("unexpected manager request: %v", args)
				}
				if strings.HasPrefix(tc.version, "219") && strings.Contains(args[1], "InvocationID") {
					return "", errors.New("old systemctl returns failure for the unknown property")
				}
				return tc.status, nil
			}
			err := checkLinuxBootOwner(unit, 1234, tc.env, systemctl, func(path string, pid int, cgroup string) error {
				proof = true
				if path != "/etc/systemd/system/"+unit || pid != 1234 || cgroup != "/system.slice/"+unit {
					t.Fatalf("wrong proof target: %q %d %q", path, pid, cgroup)
				}
				return tc.proof
			})
			if (err == nil) != tc.wantOK || proof != tc.wantProof {
				t.Fatalf("boot proof=%t, err=%v, want proof=%t, success=%t", proof, err, tc.wantProof, tc.wantOK)
			}
		})
	}
}

func TestLinux219UnitUsesItsNativeRateLimitAndCgroup(t *testing.T) {
	const exe, dir, addr = "/volume1/path $x %p/zwai", "/volume1/data", "127.0.0.1:8787"
	const uid = 1024
	unit := linuxHostUnitName(uid, dir)
	args := []string{exe, "host-supervise", "--unit", unit, "--data-dir", dir, "--addr", addr}
	raw := strings.Join(args, "\x00") + "\x00"
	expected, err := legacyUnitForProcess("/etc/systemd/system/"+unit, uid, raw)
	if err != nil || !strings.Contains(expected, "[Service]\nType=simple\nStartLimitInterval=0\nUser=1024") ||
		!strings.Contains(expected, `ExecStart="/volume1/path $x %%p/zwai"`) {
		t.Fatalf("generated legacy unit was refused: %v\n%s", err, expected)
	}
	for _, altered := range []string{
		strings.TrimSuffix(raw, "\x00"),
		strings.Replace(raw, unit, "other.service", 1),
		strings.Replace(raw, dir, "/volume2/data", 1),
		strings.Replace(raw, addr, "127.0.0.1:0", 1),
		strings.Replace(raw, "host-supervise", "engine", 1),
	} {
		if _, err := legacyUnitForProcess("/etc/systemd/system/"+unit, uid, altered); err == nil {
			t.Fatalf("an unrelated legacy process command passed: %q", altered)
		}
	}
	const group = "/system.slice/zwai-host.service"
	if !linuxProcessMatchesServiceGroup("9:cpuset:/\n1:name=systemd:"+group+"\n", group) ||
		linuxProcessMatchesServiceGroup("9:cpuset:"+group+"\n", group) ||
		linuxProcessMatchesServiceGroup("1:name=systemd:"+group+"/delegate\n", group) {
		t.Fatal("legacy boot proof did not bind the exact systemd cgroup")
	}
	got := linuxSystemctlArgs([]string{"show", "--property=MainPID,Restart", "zwai-host.service"})
	want := []string{"--system", "--no-pager", "show", "--property=MainPID", "--property=Restart", "zwai-host.service"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("old systemctl needs individual property arguments: %q", got)
	}
}

func TestLinuxBootOwnerRejectsAnInvalidServiceIdentityBeforeProbing(t *testing.T) {
	for _, unit := range []string{"", "-foreign.service", "/tmp/foreign.service", "foreign.socket"} {
		if err := verifyBootOwner(t.Context(), unit, 2); err == nil || !strings.Contains(err.Error(), "enabled systemd system service") {
			t.Fatalf("invalid unit %q bypassed service-name admission: %v", unit, err)
		}
	}
	if err := verifyBootOwner(t.Context(), "zwai-host.service", 1); err == nil {
		t.Fatal("PID 1 cannot be the host supervisor")
	}
	if err := verifyLegacyLinuxBoot("/missing", 0, "/system.slice/zwai-host.service"); err == nil ||
		!strings.Contains(err.Error(), "direct parent") {
		t.Fatalf("a missing supervisor reached file verification: %v", err)
	}
}

func TestLinuxHostInstallChecksPIDFDWithoutSignallingTheEngine(t *testing.T) {
	fd, kernelErr := unix.PidfdOpen(os.Getpid(), 0)
	if kernelErr == nil {
		defer unix.Close(fd)
		kernelErr = unix.PidfdSendSignal(fd, 0, nil, 0)
	}
	err := checkLinuxInstallPIDFD()
	if kernelErr == nil {
		if err != nil {
			t.Fatalf("supported process identity did not pass the preflight: %v", err)
		}
		return
	}
	if !errors.Is(err, kernelErr) || !strings.Contains(err.Error(), "stop it through its current launcher") {
		t.Fatalf("the live preflight failed to report kernel refusal %v: %v", kernelErr, err)
	}
}

func TestLegacyBootAcceptsOnlyTheExactRootOwnedRegularUnit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "zwai.service")
	const expected = "exact unit"
	write := func(t *testing.T, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := verifyLegacyUnitFile(path, expected); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the missing fragment returned %v", err)
	}
	write(t, expected, 0o644)
	if err := verifyLegacyUnitFile(path, expected); (err == nil) != (os.Geteuid() == 0) {
		t.Fatalf("the unit's owner did not govern admission: %v", err)
	}
	for _, tc := range []struct {
		name, content string
		mode          os.FileMode
	}{
		{"same-size different unit", "other unit", 0o644},
		{"modified length", expected + " extra directive", 0o644},
		{"writable by another user", expected, 0o664},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(t, tc.content, tc.mode)
			if err := verifyLegacyUnitFile(path, expected); err == nil {
				t.Fatal("admitted an altered fragment")
			}
		})
	}
	alias := filepath.Join(dir, "link.service")
	write(t, expected, 0o644)
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	if err := verifyLegacyUnitFile(alias, expected); !errors.Is(err, unix.ELOOP) {
		t.Fatalf("the fragment must not be a symlink: %v", err)
	}
}
