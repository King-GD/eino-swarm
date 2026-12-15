package tools

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"

	einoexec "github.com/LubyRuffy/eino-tools/exec"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"golang.org/x/sys/windows"

	"github.com/LubyRuffy/eino-swarm/internal/winjob"
)

// A cold PowerShell launch can take over ten seconds on Windows on Arm
// running an x64 binary. An explicit shorter deadline still includes startup.
const (
	windowsDefaultTimeoutMS = 30_000
	windowsMaxTimeoutMS     = 300_000
)

// Reuse the foreground runner's streams, work directory and result format.
// Windows does not publish long-running command sessions.
type powerShellExec struct{ managedWorkspaceExec }

func platformExec(workspace string) (tool.InvokableTool, error) {
	return &powerShellExec{managedWorkspaceExec{workspaceDir: workspace}}, nil
}

func (*powerShellExec) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: einoexec.ToolName,
		Desc: "Run a non-interactive Windows PowerShell command without loading profiles. Use PowerShell syntax and cmd.exe /c for commands built into cmd.",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"command":       {Type: schema.String, Required: true, Desc: "The Windows PowerShell command or script to run."},
			"cwd":           {Type: schema.String, Desc: "Working directory, relative to the workspace or absolute."},
			"stdin":         {Type: schema.String, Desc: "Text fed to standard input."},
			"timeout_ms":    {Type: schema.Integer, Desc: fmt.Sprintf("Foreground timeout in milliseconds, including PowerShell startup. Default %d, maximum %d.", windowsDefaultTimeoutMS, windowsMaxTimeoutMS)},
			"max_output_kb": {Type: schema.Integer, Desc: "Maximum KB captured per output stream."},
			"env":           {Type: schema.Object, Desc: "Environment variables for this command."},
		}),
	}, nil
}

func managedExecSupported() bool { return false }

func workspaceCommand(script string, pipefail bool, timeoutMS int64) (*exec.Cmd, int64, error) {
	if pipefail {
		return nil, 0, errors.New("pipefail is unavailable in Windows PowerShell. The command did not run")
	}
	if timeoutMS == 0 {
		timeoutMS = windowsDefaultTimeoutMS
	}
	// Windows PowerShell otherwise uses the OEM code page for redirected
	// streams. Set the console and pipeline encodings before the user script.
	const utf8 = "[Console]::OutputEncoding=[Console]::InputEncoding=$OutputEncoding=[Text.UTF8Encoding]::new($false)\n"
	cmd := exec.Command(WindowsShell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", utf8+script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
	return cmd, min(timeoutMS, windowsMaxTimeoutMS), nil
}

func startManagedExecProcess(ctx context.Context, cmd *exec.Cmd) (func() (int, error), error) {
	// Foreground calls must join the job even on cancellation. No session
	// observer can take over the process between Start and assignment.
	err := winjob.Run(ctx, cmd)
	if cmd.Process == nil {
		return nil, err
	}
	return func() (int, error) { return cmd.ProcessState.ExitCode(), err }, nil
}
