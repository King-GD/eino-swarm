package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/components/model"
)

func TestLocalModelTimeoutOverridesReachNewAndRetriedChatRequests(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		managed          bool
	}{
		{
			name: "configured Chat Completions",
			path: "/v1/chat/completions",
			body: "data: {\"id\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ready\"},\"finish_reason\":null}]}\n\n" +
				"data: {\"id\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		},
		{
			name:    "managed Responses",
			path:    "/v1/responses",
			body:    fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":%s}\n\n", responsesTimeoutFixture),
			managed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var slowHeaders atomic.Bool
			slowHeaders.Store(true)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("chat request lost the admitted endpoint or credential")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				if slowHeaders.Load() && !waitModelTimeoutFixture(r.Context()) {
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				if waitModelTimeoutFixture(r.Context()) {
					_, _ = io.WriteString(w, tc.body)
				}
			}))
			defer server.Close()

			cfg, err := config.Load(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg.ModelTimeouts = config.ModelTimeoutConfig{FirstByteTimeoutSeconds: 1, StreamIdleTimeoutSeconds: 1}
			const name = "chat"
			id := config.DefaultProviderID
			if !tc.managed {
				cfg.Product.Mode = config.ProductModeLocal
				cfg.Models.Providers[0] = config.Provider{
					ID: id, BaseURL: server.URL + "/v1", Model: name, APIKey: "fixture",
					FirstByteTimeoutSeconds: 7, TimeoutSeconds: 7,
				}
			}
			pool := New(cfg)
			if tc.managed {
				id = accountTestID
				source, err := NewAccountSource(id, "Managed fixture", server.URL+"/v1", "fixture", Catalog{Names: []string{name}})
				if err != nil {
					t.Fatal(err)
				}
				source.SetModelPolicy(false, map[string]string{"conversation": name})
				source.SetCapabilities(&SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]RoleCapability{
					"conversation": {Supported: true, Available: true, Endpoints: []string{config.APIModeResponses}},
				}})
				pool.SetAccountSource(source)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			// Isolate the two actual HTTP clocks from shared origin cooldown.
			requestCtx := WithIsolatedRecovery(ctx)
			current, err := pool.ModelBuilder(ctx, id, name, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			existing := current("manager", "manager")
			_, err = runResponsesTimeoutCall(requestCtx, existing, true)
			var first FirstByteTimeoutError
			if !errors.As(err, &first) || first.Wait != time.Second {
				t.Fatalf("local initial wait = %v, want a typed 1s header timeout", err)
			}

			if err := cfg.Update(func(next *config.Config) error {
				next.ModelTimeouts = config.ModelTimeoutConfig{FirstByteTimeoutSeconds: 2, StreamIdleTimeoutSeconds: 2}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			pool.Invalidate()

			slowHeaders.Store(false)
			_, err = runResponsesTimeoutCall(requestCtx, existing, true)
			var idle IdleTimeoutError
			if !errors.As(err, &idle) || idle.Idle != time.Second {
				t.Fatalf("already-open chat client changed its idle timeout: %v", err)
			}

			// Each wait now fits independently, although their sum exceeds 2s.
			// This catches an accidental overall deadline on a new or retried call.
			slowHeaders.Store(true)
			for _, mode := range []struct {
				name  string
				build func(context.Context, string, string, string, Recorder) (func(string, string) model.BaseChatModel, error)
			}{
				{"new conversation", pool.ModelBuilder},
				{"same-turn retry", pool.ResumeModelBuilder},
			} {
				t.Run(mode.name, func(t *testing.T) {
					builder, err := mode.build(ctx, id, name, "", nil)
					if err != nil {
						t.Fatal(err)
					}
					got, err := runResponsesTimeoutCall(requestCtx, builder("manager", "manager"), true)
					if err != nil || got != "ready" {
						t.Fatalf("slow chat returned %q, err = %v", got, err)
					}
				})
			}
		})
	}
}

func waitModelTimeoutFixture(ctx context.Context) bool {
	timer := time.NewTimer(1350 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
