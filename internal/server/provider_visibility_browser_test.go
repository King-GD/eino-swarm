package server_test

import (
	"context"
	"net"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/frontend"
	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
)

func TestProviderVisibilityBrowserFixture(t *testing.T) {
	address := os.Getenv("ZWAI_PROVIDER_VISIBILITY_BROWSER")
	if address == "" {
		t.Skip("provider visibility browser fixture was not requested")
	}
	if host, _, err := net.SplitHostPort(address); err != nil || host != "127.0.0.1" {
		t.Fatal("browser fixture requires a loopback address")
	}
	assets := frontend.Assets()
	if assets == nil {
		t.Fatal("build the frontend before running the browser fixture")
	}
	account := startAccountHarness(t, true, true, app.Options{Addr: address, Assets: assets})
	account.waitAccount(remote.AccountReady)
	if _, err := account.app.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- account.app.Serve() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		shutdownCtx, finish := context.WithTimeout(context.Background(), 5*time.Second)
		defer finish()
		account.app.Shutdown(shutdownCtx)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}
