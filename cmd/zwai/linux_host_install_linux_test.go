package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLinuxHostInstallAsksBeforeEnablingBootService(t *testing.T) {
	for _, tc := range []struct {
		answer   string
		shutdown bool
		want     bool
	}{
		{answer: "yes\n", want: true},
		{answer: "n\n"},
		{answer: "\n"},
		{answer: "yes, maybe\n"},
		{answer: "yes\n", shutdown: true},
	} {
		t.Run(fmt.Sprintf("%q/stop=%t", tc.answer, tc.shutdown), func(t *testing.T) {
			input, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err := writer.WriteString(tc.answer); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			stop := make(chan os.Signal)
			if tc.shutdown {
				close(stop)
			}
			accepted, stopped := confirmLinuxHostInstall(input, &output, stop)
			if accepted != tc.want || stopped != tc.shutdown || !strings.Contains(output.String(), "sudo") {
				t.Fatalf("consent=%t stopped=%t prompt=%q", accepted, stopped, output.String())
			}
		})
	}
}

func TestLinuxHostUnitPreservesLiteralPathsAndUnprivilegedUser(t *testing.T) {
	exe, data := "/home/service/%p $tool/zwai", "/home/service/%t $db/data"
	unit, err := linuxHostUnit(1001, exe, data, "[::1]:8787", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		"User=1001\n", "Type=exec\n", "Restart=always\n", "KillMode=control-group\n", "StartLimitIntervalSec=0\n",
		`ExecStart="/home/service/%%p $tool/zwai" "host-supervise"`,
		`"--data-dir" "/home/service/%%t $$db/data" "--addr" "[::1]:8787"`,
		"WantedBy=multi-user.target\n",
	} {
		if !strings.Contains(unit, field) {
			t.Errorf("missing %q in:\n%s", field, unit)
		}
	}
	if _, err := linuxHostUnit(1001, exe, data+"\nUser=0", "127.0.0.1:8787", false); err == nil {
		t.Fatal("accepted a path that can write another unit directive")
	}
	if linuxHostUnitName(1001, data) == linuxHostUnitName(1002, data) ||
		linuxHostUnitName(1001, data) == linuxHostUnitName(1001, data+"2") {
		t.Fatal("different host installations share a unit name")
	}
	for _, addr := range []string{"127.0.0.1:0", "localhost", "[::1]:65536"} {
		if validateLinuxHostInstallAddress(addr) == nil {
			t.Errorf("accepted unstable listener %q", addr)
		}
	}
	if validateLinuxHostInstallAddress("[::1]:8787") != nil {
		t.Fatal("refused a fixed IPv6 listener")
	}
	if got := shellLinuxInstallArg("a'b"); got != "'a'\\''b'" {
		t.Fatalf("interactive command hint changed path: %s", got)
	}
}

func TestLinuxHostServiceRegistrationKeepsTheOldEngineUntilBootIsEnabled(t *testing.T) {
	refused := errors.New("injected operation failure")
	for _, tc := range []struct {
		name     string
		fails    string
		managed  bool
		existing bool
		steps    []string
		remains  bool
	}{
		{"successful handoff", "", false, false, []string{"show", "verify", "daemon-reload", "enable", "retire", "start"}, true},
		{"bad unit keeps old engine", "verify", false, false, []string{"show", "verify"}, false},
		{"unconfirmed boot setup keeps old engine", "enable", false, false, []string{"show", "verify", "daemon-reload", "enable", "disable", "daemon-reload"}, false},
		{"failed handoff leaves registered unit retryable", "retire", false, false, []string{"show", "verify", "daemon-reload", "enable", "retire"}, true},
		{"failed service start preserves boot owner", "start", false, false, []string{"show", "verify", "daemon-reload", "enable", "retire", "start"}, true},
		{"retry never retires the new supervisor", "", true, true, []string{"show", "verify", "daemon-reload", "enable", "start"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "zwai-test.service")
			const body = "fixture unit"
			if tc.existing {
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var steps []string
			run := func(step string) error {
				steps = append(steps, step)
				if step == tc.fails {
					return refused
				}
				return nil
			}
			err := registerLinuxHostService(path, body, tc.managed, func() error { return run("retire") },
				func(args ...string) (string, error) { return "", run(args[0]) },
				func(installed string) error {
					raw, err := os.ReadFile(installed)
					if err != nil || string(raw) != body {
						t.Fatalf("unit not installed before validation: %s %v", raw, err)
					}
					return run("verify")
				})
			if (tc.fails == "" && err != nil) || (tc.fails != "" && !errors.Is(err, refused)) || !reflect.DeepEqual(steps, tc.steps) {
				t.Fatalf("steps = %v, err = %v", steps, err)
			}
			raw, err := os.ReadFile(path)
			if (tc.remains && (string(raw) != body || err != nil)) || (!tc.remains && !errors.Is(err, os.ErrNotExist)) {
				t.Fatalf("generated service retention = %q, %v", raw, err)
			}
		})
	}
}

func TestLinuxHostInstallerRefusesForeignUnitsWithoutChangingThem(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "zwai-test.service")
	other := filepath.Join(root, "existing.service")
	if err := os.WriteFile(other, []byte("private service"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeLinuxHostUnit(path, "generated unit", true); err == nil {
		t.Fatal("installed a second boot owner for managed data")
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if _, err := writeLinuxHostUnit(path, "generated unit", false); err == nil {
		t.Fatal("replaced an unrelated unit link")
	}
	raw, err := os.ReadFile(other)
	if err != nil || string(raw) != "private service" {
		t.Fatalf("foreign unit changed: %q %v", raw, err)
	}
}

func TestLinuxHostInstallLeavesTheEngineUpIfAnotherProcessOwnsTheNewPort(t *testing.T) {
	running, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	oldURL := "http://" + running.Addr().String()
	if err := preflightLinuxInstallListener(running.Addr().String(), oldURL); err != nil {
		t.Fatalf("refused to retain the running engine's endpoint: %v", err)
	}
	if err := preflightLinuxInstallListener(other.Addr().String(), oldURL); err == nil {
		t.Fatal("an unrelated listener was accepted before handoff")
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if err := preflightLinuxInstallListener(other.Addr().String(), oldURL); err != nil {
		t.Fatalf("refused a free destination address: %v", err)
	}
}
