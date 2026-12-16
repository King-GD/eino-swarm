//go:build !windows

package tools

import (
	"os/exec"

	einoexec "github.com/LubyRuffy/eino-tools/exec"
	"github.com/cloudwego/eino/components/tool"
)

func platformExec(workspace string) (tool.InvokableTool, error) {
	return einoexec.New(einoexec.Config{DefaultBaseDir: workspace})
}

func workspaceCommand(script string, pipefail bool, timeoutMS int64) (*exec.Cmd, int64, error) {
	shell, err := exec.LookPath("bash")
	if err != nil {
		// Match the legacy workspace tool when PATH has no bash.
		shell = "/bin/bash"
	}
	shellArgs := []string{"--noprofile", "--norc"}
	if pipefail {
		shellArgs = append(shellArgs, "-o", "pipefail")
	}
	cmd := exec.Command(shell, append(shellArgs, "-c", script)...)
	return cmd, timeoutMS, nil
}
