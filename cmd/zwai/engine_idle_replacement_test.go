package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

func TestIdleHandoffWaitsForTheExactHolderWithoutSignallingIt(t *testing.T) {
	dir := t.TempDir()
	holder := startLeaseHolder(t, dir)
	var refused atomic.Bool
	var waitingProbes atomic.Int32
	waited := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/engine/restart" && r.Method == http.MethodPost {
			refused.Store(true)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"code":"engine_stopping"}`)
			return
		}
		if refused.Load() && waitingProbes.Add(1) == 2 {
			close(waited)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data_dir": dir, "mock": true, "version": "previous build"})
	}))
	defer srv.Close()
	if err := lease.Publish(dir, lease.Record{PID: holder.Process.Pid, URL: srv.URL, Mock: true, Version: "previous build"}); err != nil {
		t.Fatal(err)
	}

	oldLoader, oldLauncher := loadEngineFrontend, launchEngine
	t.Cleanup(func() { loadEngineFrontend, launchEngine = oldLoader, oldLauncher })
	loadEngineFrontend = func(context.Context) (fs.FS, error) { return nil, nil }
	reachedLaunch := errors.New("replacement launch reached")
	launchEngine = func(ctx context.Context, dir, _ string, _ bool) (string, error) {
		if lease.Busy(dir) {
			return "", errors.New("replacement attempted while the old engine held the lease")
		}
		if policy, ok := ctx.Value(engineStartupPolicyKey{}).(engineStartupPolicy); ok && policy.forwardOnly {
			return "", errors.New("idle refusal was mistaken for a durable handoff receipt")
		}
		return "", reachedLaunch
	}
	result, joined := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(joined)
		_, err := ensureEngineRecord(dir, "127.0.0.1:0", true)
		result <- err
	}()
	defer func() {
		_ = holder.Process.Kill()
		<-joined
	}()
	select {
	case <-waited:
	case err := <-result:
		t.Fatalf("launcher returned before waiting for the idle holder: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("launcher did not poll for the idle holder's departure")
	}
	if !lease.Busy(dir) {
		t.Fatal("launcher signalled the holder after an idle refusal")
	}
	// The test owns this helper. Only its explicit exit can release the
	// lease and let the launcher reach a replacement.
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, reachedLaunch) {
			t.Fatalf("launcher did not continue after confirmed departure: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("launcher did not finish after the idle holder exited")
	}
}
