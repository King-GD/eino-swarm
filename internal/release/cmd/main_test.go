package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublisherFlagsFailBeforeAnyUpload(t *testing.T) {
	for _, args := range [][]string{{"-unknown"}, {"-version", "dirty", "-check"}, {"-version", "1.2.3", "-dir", t.TempDir(), "-platform", "android", "-target", "source"}} {
		if err := publish(args); err == nil {
			t.Fatal(args)
		}
	}
}

func TestPublisherReceivesExpectedDigestBeforeStartingGitHub(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "gh-called")
	t.Setenv("GH_MARKER", marker)
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nprintf called > \"$GH_MARKER\"\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	const filename = "zwai-1.2.3-android.apk"
	if err := os.WriteFile(filepath.Join(dir, filename), []byte("changed installer"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ flag, message string }{
		{"", "non-empty JSON map"},
		{"null", "non-empty JSON map"},
		{"{broken", "non-empty JSON map"},
		{`{"` + filename + `":"` + strings.Repeat("0", 64) + `"}`, "differs from expected SHA-256"},
	} {
		err := publish([]string{"-version", "1.2.3", "-dir", dir, "-platform", "android", "-expected-sha256", tt.flag})
		if err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Fatalf("flag %q: error %v, want %q", tt.flag, err, tt.message)
		}
	}
	err := publish([]string{"-version", "1.2.3", "-dir", dir, "-platform", "android",
		"-expected-sha256", `{"` + filename + `":"` + strings.Repeat("0", 64) + `"}`,
		"-expected-sha256", "{}"})
	if err == nil || !strings.Contains(err.Error(), "non-empty JSON map") {
		t.Fatalf("an empty repeated flag passed validation: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("GitHub executed before validating the accepted bytes: %v", err)
	}
}

func TestPublisherPreflightWithGH(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if err := publish([]string{"-version", "1.2.3", "-check"}); err != nil {
		t.Fatal(err)
	}
}
