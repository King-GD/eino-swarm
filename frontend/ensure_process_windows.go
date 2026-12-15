package frontend

import (
	"context"
	"os/exec"

	"github.com/LubyRuffy/eino-swarm/internal/winjob"
)

func runBuildCommand(ctx context.Context, cmd *exec.Cmd) error {
	return winjob.Run(ctx, cmd)
}
