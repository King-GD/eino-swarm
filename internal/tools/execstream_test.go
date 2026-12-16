package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	einoexec "github.com/LubyRuffy/eino-tools/exec"
)

func TestBindExecOutputForwardsStdoutBeforeWait(t *testing.T) {
	ws := t.TempDir()
	set, err := Build(t.Context(), configFor(t), ws)
	if err != nil {
		t.Fatal(err)
	}
	tl := find(t, set, einoexec.ToolName)
	// Only a live observation can release the second write. A cold shell
	// can take longer to start than a fixed pause between writes.
	args := `{"command":"printf a; until test -f received; do sleep 0.05; done; printf b","timeout_ms":20000}`
	if runtime.GOOS == "windows" {
		args = `{"command":"[Console]::Write('a'); while (!(Test-Path received)) { Start-Sleep -Milliseconds 50 }; [Console]::Write('b')","timeout_ms":20000}`
	}

	first := make(chan string, 1)
	var mu sync.Mutex
	var latest string
	owner, cancel := context.WithCancel(t.Context())
	ctx := BindToolOutput(owner, func(text string) {
		mu.Lock()
		latest = text
		mu.Unlock()
		select {
		case first <- text:
		default:
		}
	}, einoexec.ToolName, "c1")

	done := make(chan struct{})
	var result string
	go func() {
		defer close(done)
		result, _ = tl.InvokableRun(ctx, args)
	}()
	defer func() {
		cancel()
		<-done
	}()

	select {
	case got := <-first:
		var payload map[string]string
		if err := json.Unmarshal([]byte(got), &payload); err != nil {
			t.Fatalf("live payload not JSON: %v (%s)", err, got)
		}
		if payload["stdout"] != "a" {
			t.Fatalf("first live stdout = %q", payload["stdout"])
		}
		if err := os.WriteFile(filepath.Join(ws, "received"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	case <-done:
		t.Fatalf("exec finished before a live chunk: %s", result)
	case <-time.After(20 * time.Second):
		t.Fatal("no output before command deadline")
	}

	<-done
	if !strings.Contains(result, `"stdout":"ab"`) && !strings.Contains(result, `"stdout": "ab"`) {
		t.Fatalf("final result missing both chunks: %s", result)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(latest, `"stdout":"ab"`) && !strings.Contains(latest, "ab") {
		t.Fatalf("accumulated live text: %s", latest)
	}
}

func TestToolOutputEmitterBelongsToTheInvocation(t *testing.T) {
	parent := context.Background()
	var got string
	ctx := BindToolOutput(parent, func(text string) { got = text }, "other", "call")
	if ToolOutputEmitter(parent) != nil || BindToolOutput(parent, nil, "other", "call") != parent {
		t.Fatal("emitter leaked into a context without an invocation")
	}
	emit := ToolOutputEmitter(ctx)
	if emit == nil {
		t.Fatal("tool has no live output sink")
	}
	emit("Working through the inputs")
	if got != "Working through the inputs" {
		t.Fatalf("wrong invocation output: %q", got)
	}
}

func TestBindExecOutputIgnoresOtherTools(t *testing.T) {
	for _, name := range []string{"read", "python_runner"} {
		called := false
		ctx := BindExecOutput(context.Background(), func(string) { called = true }, name, "c1")
		if ctx != context.Background() {
			t.Fatalf("%s must not wrap the context", name)
		}
		if called {
			t.Fatalf("listener must not fire for %s", name)
		}
	}
}

func TestBindExecOutputIgnoresANilEmitter(t *testing.T) {
	ctx := BindExecOutput(context.Background(), nil, einoexec.ToolName, "c1")
	if ctx != context.Background() {
		t.Fatal("a nil emitter must not wrap the context")
	}
}

func TestBindExecOutputForwardsStderr(t *testing.T) {
	set, err := Build(t.Context(), configFor(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tl := find(t, set, einoexec.ToolName)
	args := `{"command":"printf err >&2","timeout_ms":5000}`
	if runtime.GOOS == "windows" {
		args = `{"command":"[Console]::Error.Write('err')","timeout_ms":20000}`
	}
	got := make(chan string, 4)
	ctx := BindExecOutput(context.Background(), func(text string) {
		select {
		case got <- text:
		default:
		}
	}, einoexec.ToolName, "c1")
	result, err := tl.InvokableRun(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case text := <-got:
		var payload map[string]string
		if err := json.Unmarshal([]byte(text), &payload); err != nil {
			t.Fatalf("live payload not JSON: %v (%s)", err, text)
		}
		if payload["stderr"] != "err" {
			t.Fatalf("live stderr = %q", payload["stderr"])
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for live stderr: %s", result)
	}
}

func TestLiveExecJSONClipsEachStream(t *testing.T) {
	long := strings.Repeat("x", liveExecNotifyLimit+8)
	raw := liveExecJSON(long, "tail")
	var payload map[string]string
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	if got := []rune(payload["stdout"]); len(got) != liveExecNotifyLimit+1 || !strings.HasSuffix(payload["stdout"], "…") {
		t.Fatalf("stdout runes=%d suffix=%q", len(got), payload["stdout"][len(payload["stdout"])-1:])
	}
	if payload["stderr"] != "tail" {
		t.Fatalf("stderr = %q", payload["stderr"])
	}
}

func TestClipRunes(t *testing.T) {
	if got := clipRunes("ab", 0); got != "ab" {
		t.Fatalf("n=0 should leave the string, got %q", got)
	}
	if got := clipRunes("abcd", 3); got != "abc…" {
		t.Fatalf("clip = %q", got)
	}
	if got := clipRunes("目目目", 2); got != "目目…" {
		t.Fatalf("rune clip = %q", got)
	}
}
