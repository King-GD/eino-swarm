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
	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
)

const singleDeadlineHeader = 60 * time.Millisecond

func singleDeadlineModel(t *testing.T, url string, responses bool, idle time.Duration) *recordingModel {
	t.Helper()
	p := config.Provider{ID: "fixture", BaseURL: url, Model: "fixture"}
	client := chatHTTPClient(idle, singleDeadlineHeader)
	m := &recordingModel{providerID: p.ID, model: p.Model, baseURL: url}
	if responses {
		var err error
		m.inner, err = newResponsesModelWithClient(p, client)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		chat, err := openaimodel.NewChatModel(context.Background(), &openaimodel.ChatModelConfig{
			BaseURL: url, Model: p.Model, HTTPClient: client,
		})
		if err != nil {
			t.Fatal(err)
		}
		m.inner = &exclusiveContentModel{inner: chat}
	}
	return m
}

func singleDeadlineFixture(w http.ResponseWriter, responses bool) {
	w.Header().Set("Content-Type", "application/json")
	if responses {
		fmt.Fprint(w, responsesTimeoutFixture)
	} else {
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ready"},"finish_reason":"stop"}]}`)
	}
}

func TestSingleGenerateDeadlineAllowsDelayedHeadersOnOneRequest(t *testing.T) {
	for _, responses := range []bool{false, true} {
		t.Run(fmt.Sprintf("responses=%t", responses), func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-time.After(3 * singleDeadlineHeader):
					singleDeadlineFixture(w, responses)
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(srv.Close)
			m := singleDeadlineModel(t, srv.URL, responses, time.Second)
			var recorded []CallRecord
			m.rec = func(r CallRecord) { recorded = append(recorded, r) }
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			content, err := runResponsesTimeoutCall(WithSingleGenerateDeadline(ctx), m, false)
			if err != nil || content != "ready" || attempts.Load() != 1 {
				t.Fatalf("want one delayed success; requests=%d output=%q err=%v", attempts.Load(), content, err)
			}
			if len(recorded) != 1 || recorded[0].ProviderID != "fixture" || recorded[0].Model != "fixture" || recorded[0].Err != nil {
				t.Fatalf("scoped request lost provider accounting: %+v", recorded)
			}
		})
	}
}

func TestSingleGenerateDeadlineRetainsCancellationAndLegacyHeaderReconnect(t *testing.T) {
	for _, responses := range []bool{false, true} {
		for _, tc := range []struct {
			name       string
			scope      bool
			deadline   bool
			stream     bool
			cancel     bool
			wantSingle bool
		}{
			{name: "deadline", scope: true, deadline: true, wantSingle: true},
			{name: "cancel", scope: true, deadline: true, cancel: true, wantSingle: true},
			{name: "ordinary", deadline: true},
			{name: "no_deadline", scope: true},
			{name: "stream", scope: true, deadline: true, stream: true},
		} {
			t.Run(fmt.Sprintf("responses=%t/%s", responses, tc.name), func(t *testing.T) {
				t.Parallel()
				var attempts atomic.Int32
				arrived := make(chan struct{})
				srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					first := attempts.Add(1) == 1
					_, _ = io.Copy(io.Discard, r.Body)
					if first {
						close(arrived)
					}
					<-r.Context().Done()
				}))
				t.Cleanup(srv.Close)
				m := singleDeadlineModel(t, srv.URL, responses, time.Second)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if tc.deadline {
					deadline := 8 * singleDeadlineHeader
					if tc.cancel {
						deadline = 5 * time.Second
					}
					var cancelDeadline context.CancelFunc
					ctx, cancelDeadline = context.WithTimeout(ctx, deadline)
					defer cancelDeadline()
				}
				if tc.scope {
					ctx = WithSingleGenerateDeadline(ctx)
				}
				if tc.cancel {
					go func() {
						select {
						case <-arrived:
							cancel()
						case <-ctx.Done():
						}
					}()
				}
				_, err := runResponsesTimeoutCall(ctx, m, tc.stream)
				var firstByte FirstByteTimeoutError
				if tc.wantSingle {
					want := context.DeadlineExceeded
					if tc.cancel {
						want = context.Canceled
					}
					if !errors.Is(err, want) || errors.As(err, &firstByte) || attempts.Load() != 1 {
						t.Fatalf("want one request ending at %v; attempts=%d err=%v", want, attempts.Load(), err)
					}
				} else if !errors.As(err, &firstByte) || firstByte.Wait != singleDeadlineHeader || attempts.Load() != 2 {
					t.Fatalf("legacy attempts=%d first-byte=%+v err=%v", attempts.Load(), firstByte, err)
				}
			})
		}
	}
}

func TestSingleGenerateDeadlineDoesNotFollowRedirectOrRetryTypedRequest(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "redirect", status: http.StatusTemporaryRedirect},
		{name: "order_and_effort", status: http.StatusBadRequest, body: `{"error":{"message":"only one system message is allowed"}}`},
		{name: "route", status: http.StatusServiceUnavailable, body: `{"error":{"code":"provider_unavailable","message":"no healthy provider can serve this model"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if attempts.Add(1) > 1 {
					singleDeadlineFixture(w, true)
					return
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/redirected")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			t.Cleanup(srv.Close)
			m := singleDeadlineModel(t, srv.URL, true, time.Second)
			m.optionalEffort, m.reasoning = true, config.ReasoningLow
			m.gate = newBackoffGateWithClock(time.Millisecond, time.Millisecond, nil)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := m.Generate(WithSingleGenerateDeadline(ctx), []*schema.Message{
				schema.SystemMessage("first"), schema.UserMessage("work"), schema.SystemMessage("later"),
			})
			if HTTPStatus(err) != tc.status || attempts.Load() != 1 {
				t.Fatalf("scoped rejection status=%d want=%d attempts=%d err=%v", HTTPStatus(err), tc.status, attempts.Load(), err)
			}
		})
	}
}

func TestSingleGenerateDeadlineRetainsTheResponseBodyIdleLimit(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	m := singleDeadlineModel(t, srv.URL, true, 90*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := runResponsesTimeoutCall(WithSingleGenerateDeadline(ctx), m, false)
	if !errors.Is(err, ErrIdleTimeout) || ctx.Err() != nil || attempts.Load() != 1 {
		t.Fatalf("want a single body-idle failure inside the request deadline; attempts=%d err=%v", attempts.Load(), err)
	}
}

func TestOrdinaryModelClientKeepsTheStandardRedirectLimit(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Location", r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	m := singleDeadlineModel(t, srv.URL, true, time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := runResponsesTimeoutCall(ctx, m, false)
	if err == nil || attempts.Load() != 10 {
		t.Fatalf("ordinary redirect budget: attempts=%d err=%v", attempts.Load(), err)
	}
}
