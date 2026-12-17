//go:build windows

package lease

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
)

func TestWindowsLeasePublicationSurvivesAnOpenDiscoveryReader(t *testing.T) {
	dir := t.TempDir()
	before := Record{PID: os.Getpid(), URL: "http://127.0.0.1", Startup: "restoring"}
	if err := Publish(dir, before); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fileName)
	f, err := atomicfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	after := before
	after.Startup = "ready"
	// The desktop can be reading the first lease exactly when startup publishes
	// readiness. Its open handle must not abort the only new engine.
	if err := Publish(dir, after); err != nil {
		t.Fatalf("publishing readiness while discovery reads the old record: %v", err)
	}
	oldBody, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	newBody, err := atomicfile.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body []byte
		want string
	}{{oldBody, "restoring"}, {newBody, "ready"}} {
		var record Record
		if err := json.Unmarshal(tc.body, &record); err != nil || record.Startup != tc.want {
			t.Fatalf("record=%q, want complete %s record, err=%v", tc.body, tc.want, err)
		}
	}
}

func TestWindowsOrdinaryFileReaderReproducesTheStartupFailure(t *testing.T) {
	dir := t.TempDir()
	if err := Publish(dir, Record{PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	source := filepath.Join(dir, "replacement")
	if err := os.WriteFile(source, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	err = os.Rename(source, filepath.Join(dir, fileName))
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) && !errors.Is(err, syscall.Errno(32) /* ERROR_SHARING_VIOLATION */) {
		t.Fatalf("ordinary Windows read handle should reproduce the replacement refusal: %v", err)
	}
}

func TestWindowsLeasePathsKeepLongAndNetworkIdentities(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("long-path-", 12), strings.Repeat("nested-", 16))
	if err := Publish(dir, Record{PID: os.Getpid(), Startup: "restoring"}); err != nil {
		t.Fatal(err)
	}
	f, err := atomicfile.Open(filepath.Join(dir, fileName))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Publish(dir, Record{PID: os.Getpid(), Startup: "ready"}); err != nil {
		t.Fatal(err)
	}
	body, err := atomicfile.ReadFile(filepath.Join(dir, fileName))
	if err != nil || !strings.Contains(string(body), `"startup":"ready"`) {
		t.Fatalf("long path record=%q, err=%v", body, err)
	}
}
