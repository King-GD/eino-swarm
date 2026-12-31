//go:build unix

package lease

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestKillReportsAProcessThatSurvivesBothSignals(t *testing.T) {
	prev := killProcess
	t.Cleanup(func() { killProcess = prev })
	killProcess = func(int) error { return nil }
	cmd := exec.Command("bash", "-c", "trap '' TERM; sleep 30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	time.Sleep(200 * time.Millisecond)
	err := Kill(cmd.Process.Pid)
	if err == nil || !strings.Contains(err.Error(), "did not exit") {
		t.Fatalf("err=%v", err)
	}
}
