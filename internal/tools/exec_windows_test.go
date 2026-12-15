package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"golang.org/x/sys/windows"
)

// Exercise the same foreground tool that both the manager and workers get on
// an ordinary Windows installation without developer utilities on PATH.
func windowsWorkspace(t *testing.T) (tool.InvokableTool, string) {
	t.Helper()
	shell, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(shell))
	if _, err := exec.LookPath("bash"); err == nil {
		t.Fatal("test requires a PATH without bash")
	}
	ws := filepath.Join(t.TempDir(), "work spaces")
	set, err := Build(t.Context(), configFor(t), ws)
	if err != nil {
		t.Fatal(err)
	}
	run := find(t, set, "exec")
	if ManagedExecSupported() || ManagedExec(run) != run {
		t.Fatal("Windows must remain foreground only")
	}
	return run, ws
}

type windowsResult struct {
	Out       string `json:"stdout"`
	Err       string `json:"stderr"`
	Detail    string `json:"error"`
	Exit      int    `json:"exit_code"`
	Failed    bool   `json:"failed"`
	Timeout   int    `json:"timeout_ms"`
	Command   string `json:"full_command"`
	Resolved  string `json:"resolved_exec"`
	Truncated bool   `json:"truncated"`
}

func callWindowsExec(t *testing.T, ctx context.Context, run tool.InvokableTool, args map[string]any) windowsResult {
	t.Helper()
	input, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	response, err := run.InvokableRun(ctx, string(input))
	var result windowsResult
	if err != nil || json.Unmarshal([]byte(response), &result) != nil {
		t.Fatalf("exec: %v, %s", err, response)
	}
	return result
}

func TestWindowsWorkspaceDescribesTheShellThatRunsTheCommand(t *testing.T) {
	run, ws := windowsWorkspace(t)
	info, err := run.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	params, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	command, ok := params.Properties.Get("command")
	if !ok || !strings.Contains(info.Desc, "PowerShell") || !strings.Contains(command.Description, "PowerShell") || strings.Contains(strings.ToLower(info.Desc+" "+command.Description), "bash") {
		t.Errorf("model shell description and command schema: %s %+v", info.Desc, command)
	}
	timeout, ok := params.Properties.Get("timeout_ms")
	if !ok || !regexp.MustCompile(`\b30000\b.*\b300000\b`).MatchString(timeout.Description) {
		t.Error("the tool must advertise the PowerShell default and maximum timeouts")
	}
	for _, param := range []string{"base_dir", "pipefail", "yield_after_ms"} {
		if _, ok := params.Properties.Get(param); ok {
			t.Errorf("advertises %s", param)
		}
	}
	sub := "子目录"
	if err := os.Mkdir(filepath.Join(ws, sub), 0o700); err != nil {
		t.Fatal(err)
	}
	script := `Write-Output ("'中文' " + $env:ZWAI_EXEC_TEST)
[Console]::WriteLine([Console]::ReadLine())
(Get-Location).Path
1..3 | ForEach-Object { $_ * 2 } | Measure-Object -Sum | Select-Object -ExpandProperty Sum
[Console]::Error.Write('错误流')`
	got := callWindowsExec(t, t.Context(), run, map[string]any{"command": script, "stdin": "输入 测试\n", "cwd": sub, "env": map[string]string{"ZWAI_EXEC_TEST": "环境"}})
	want := "'中文' 环境\n输入 测试\n" + filepath.Join(ws, sub) + "\n12"
	if got.Failed || got.Exit != 0 || strings.TrimSpace(strings.ReplaceAll(got.Out, "\r\n", "\n")) != want || got.Err != "错误流" || got.Command != script || !strings.EqualFold(filepath.Base(got.Resolved), "powershell.exe") || got.Timeout != 30000 {
		t.Fatalf("PowerShell command result: %+v", got)
	}
}

func TestWindowsWorkspaceReportsErrorsAndKeepsTheForegroundBudget(t *testing.T) {
	run, ws := windowsWorkspace(t)
	bad := callWindowsExec(t, t.Context(), run, map[string]any{"command": "Set-Content blocked.txt unsafe", "pipefail": true})
	if !bad.Failed || !strings.Contains(bad.Detail, "pipefail") {
		t.Fatalf("unsupported option ran: %+v", bad)
	}
	if _, err := os.Stat(filepath.Join(ws, "blocked.txt")); !os.IsNotExist(err) {
		t.Fatal("unsupported command created a file")
	}
	result := callWindowsExec(t, t.Context(), run, map[string]any{"command": "[Console]::Write('x'*2048); exit 7", "timeout_ms": 500000, "max_output_kb": 1})
	if !result.Failed || result.Exit != 7 || !result.Truncated || len(result.Out) != 1024 || result.Timeout != 300000 {
		t.Fatalf("wrong exit/budget: %+v", result)
	}
	result = callWindowsExec(t, t.Context(), run, map[string]any{"command": "Start-Sleep -Milliseconds 4000", "timeout_ms": 150})
	if !result.Failed || result.Timeout != 150 || !strings.Contains(result.Detail, "deadline exceeded") {
		t.Fatalf("timeout: %+v", result)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result = callWindowsExec(t, ctx, run, map[string]any{"command": "Write-Output 1"})
	if !result.Failed || !strings.Contains(result.Detail, "canceled") {
		t.Fatalf("cancel: %+v", result)
	}
	t.Setenv("PATH", t.TempDir())
	result = callWindowsExec(t, t.Context(), run, map[string]any{"command": "Write-Output 1"})
	if !result.Failed || !strings.Contains(strings.ToLower(result.Detail), "powershell") || strings.Contains(result.Detail, "bash") {
		t.Fatalf("missing shell: %+v", result)
	}
}

func TestWindowsWorkspaceDoesNotOpenAConsole(t *testing.T) {
	run, _ := windowsWorkspace(t)
	script := `Add-Type -Namespace ConsoleProbe -Name Native -MemberDefinition '
[System.Runtime.InteropServices.DllImport("kernel32.dll")] public static extern System.IntPtr GetConsoleWindow();'
[ConsoleProbe.Native]::GetConsoleWindow() -eq [IntPtr]::Zero`
	got := callWindowsExec(t, t.Context(), run, map[string]any{"command": script, "timeout_ms": 0})
	if got.Failed || got.Timeout != 30000 || strings.TrimSpace(got.Out) != "True" {
		t.Fatalf("shell console: %+v", got)
	}
}

func TestWindowsWorkspaceStopsOwnedChildrenOnReturnAndCancellation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(strconv.FormatBool(stop), func(t *testing.T) {
			run, ws := windowsWorkspace(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			script := `$child = Start-Process powershell.exe -ArgumentList '-NoProfile','-NonInteractive','-Command','Start-Sleep 20' -NoNewWindow -PassThru
[IO.File]::WriteAllText((Join-Path $PWD 'child.pid'), [string]$child.Id)
`
			if stop {
				script += "$child.WaitForExit()"
			}
			data, err := json.Marshal(map[string]any{"command": script, "timeout_ms": 25000})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			var out string
			go func() {
				defer close(done)
				var err error
				out, err = run.InvokableRun(ctx, string(data))
				if err != nil {
					out = err.Error()
				}
			}()
			defer func() {
				cancel()
				<-done
			}()
			var pid int
			until := time.Now().Add(20 * time.Second)
			for pid <= 0 {
				b, _ := os.ReadFile(filepath.Join(ws, "child.pid"))
				pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				if pid <= 0 {
					if time.Now().After(until) {
						cancel()
						<-done
						t.Fatalf("child process was not observed: %s", out)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			if stop {
				cancel()
			}
			select {
			case <-done:
				var r windowsResult
				if json.Unmarshal([]byte(out), &r) != nil || r.Failed != stop || stop && !strings.Contains(r.Detail, "canceled") {
					t.Fatal(out)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("child holding output pipes outlived its foreground owner")
			}
			h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(h)
			if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != windows.WAIT_OBJECT_0 {
				t.Fatalf("owned child %d is still running (%d, %v)", pid, state, err)
			}
		})
	}
}
