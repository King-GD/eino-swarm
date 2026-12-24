package main

import (
	"context"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/desktop"
)

const desktopRecoverySampleWait = 2 * time.Second

// Start the budget before dispatch. Reserve time for reaping top and writing
// the journal before the reporter stops waiting for the sample.
func desktopRecoverySampleContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), desktopRecoverySampleWait-500*time.Millisecond)
}

func collectDesktopRecoveryResources(ctx context.Context, engineURL string) *desktop.RecoveryResources {
	cpu := make(chan string, 1)
	go func() {
		output, err := exec.CommandContext(ctx, "/usr/bin/top", "-l", "2", "-s", "1", "-n", "0").Output()
		cpu <- desktopHostCPU(output, err)
	}()
	resources := probeDesktopRecoveryEngine(ctx, engineURL)
	resources.HostCPU = <-cpu
	return resources
}

func desktopHostCPU(output []byte, err error) string {
	if err != nil {
		return "unavailable"
	}
	usage := "unavailable"
	for _, line := range strings.Split(string(output), "\n") {
		if value, found := strings.CutPrefix(line, "CPU usage: "); found && strings.TrimSpace(value) != "" {
			usage = strings.TrimSpace(value)
		}
	}
	return usage
}

func probeDesktopRecoveryEngine(ctx context.Context, engineURL string) *desktop.RecoveryResources {
	resources := &desktop.RecoveryResources{EngineHTTP: "unavailable"}
	probeCtx, stopProbe := context.WithTimeout(ctx, 750*time.Millisecond)
	defer stopProbe()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, engineURL+"/api/meta", nil)
	if err == nil {
		response, probeErr := client.Do(request)
		switch {
		case probeErr == nil:
			resources.EngineHTTP = "responded"
			resources.EngineStatus = response.StatusCode
			_ = response.Body.Close()
		case errors.Is(probeErr, context.DeadlineExceeded):
			resources.EngineHTTP = "timeout"
		}
	}
	return resources
}
