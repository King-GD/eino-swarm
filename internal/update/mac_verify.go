package update

import (
	"context"
	"debug/macho"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// The official ZIP digest has already been checked. Verify the staged app
// and its resources before running even the command-line version probe.
func verifyMacRelease(parent context.Context, app, version, arch string) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	exe := macBinary(app)
	file, err := macho.Open(exe)
	if err != nil {
		return err
	}
	cpu, kind := file.Cpu, file.Type
	if err := file.Close(); err != nil {
		return err
	}
	if kind != macho.TypeExec || !(arch == "arm64" && cpu == macho.CpuArm64 || arch == "amd64" && cpu == macho.CpuAmd64) {
		return errBadArchive
	}
	sign := exec.CommandContext(ctx, "codesign", "--verify", "--deep", "--strict", "--all-architectures",
		`-R=identifier "app.zwai.desktop"`, app)
	if err := sign.Run(); err != nil {
		return fmt.Errorf("verify macOS update signature: %w", err)
	}
	probe := exec.CommandContext(ctx, exe, "--version")
	probe.Dir, probe.Env = app, []string{}
	out, err := probe.Output()
	if err != nil {
		return fmt.Errorf("verify macOS update version: %w", err)
	}
	if strings.TrimSpace(string(out)) != "zwai "+version {
		return errors.New("the Mac executable does not report the confirmed version")
	}
	return nil
}
