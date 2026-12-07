package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	openaiModel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestHTTP2PeerResetKeepsItsTransportCauseAndWorkerRetryBoundary(t *testing.T) {
	const requestID = "98e138fe30b7402494e7c85604ccdcbe"
	const chat = `{"choices":[{"index":0,"delta":{"role":"assistant","content":"partial fixture text"}}]}`
	const responses = `{"type":"response.output_text.delta","delta":"partial fixture text"}`
	for _, tc := range []struct {
		name          string
		frame         string
		account       string
		responses     bool
		builtins      bool
		hostedReceipt bool
		noRecorder    bool
		stopAfterRead bool
		spoof         bool
		wantRetry     bool
	}{
		{name: "chat", frame: chat, wantRetry: true},
		{name: "responses", frame: responses, responses: true, wantRetry: true},
		{name: "direct Gateway Chat", frame: chat, account: "original", wantRetry: true},
		{name: "direct Gateway Responses", frame: responses, account: "original", responses: true, wantRetry: true},
		{name: "account preset without tool events", frame: responses, account: "third_party", responses: true},
		{name: "configured hosted tools", frame: responses, responses: true, builtins: true},
		{name: "observed hosted tool", frame: responses, responses: true, hostedReceipt: true},
		{name: "observed hosted tool without a recorder", frame: responses, responses: true, hostedReceipt: true, noRecorder: true},
		{name: "late Stop retains Responses wire evidence", frame: responses, responses: true, stopAfterRead: true},
		{name: "observed chat finish", frame: `{"choices":[{"index":0,"delta":{"role":"assistant","content":"partial fixture text"},"finish_reason":"stop"}]}`},
		{name: "matching error prose", frame: responses, responses: true, spoof: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowReset := make(chan struct{})
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.ProtoMajor != 2 {
					t.Errorf("protocol is %s, want HTTP/2", r.Proto)
				}
				var wire struct {
					ToolEvents json.RawMessage `json:"tool_events"`
					Tools      []struct{ Type string }
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					t.Errorf("invalid request payload: %v", err)
				}
				if len(wire.ToolEvents) != 0 || len(wire.Tools) == 0 || wire.Tools[len(wire.Tools)-1].Type != "function" {
					t.Error("unexpected outbound tool surface")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Request-ID", requestID)
				if tc.hostedReceipt {
					_, _ = io.WriteString(w, "data: "+`{"type":"response.output_item.added","item":{"id":"web-1","type":"web_search_call","status":"in_progress"}}`+"\n\n")
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\n", tc.frame)
				w.(http.Flusher).Flush()
				select {
				case <-allowReset:
					if tc.spoof {
						_, _ = io.WriteString(w, "data: "+`{"type":"error","message":"stream error: stream ID 1; INTERNAL_ERROR; received from peer"}`+"\n\n")
						return
					}
					// net/http sends a real HTTP/2 RST_STREAM INTERNAL_ERROR.
					panic(http.ErrAbortHandler)
				case <-r.Context().Done():
				}
			}))
			server.EnableHTTP2 = true
			server.StartTLS()
			defer server.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wire := server.Client().Transport
			base := wire
			if tc.stopAfterRead {
				base = responsesRoundTripper(func(req *http.Request) (*http.Response, error) {
					resp, err := wire.RoundTrip(req)
					if err == nil {
						resp.Body = stopAfterWireReset{ReadCloser: resp.Body, cancel: cancel}
					}
					return resp, err
				})
			}
			client := &http.Client{Transport: &idleTransport{base: base, idle: 3 * time.Second}}
			p := config.Provider{ID: "fixture", BaseURL: server.URL, Model: "fixture", APIMode: config.APIModeChatCompletions}
			if tc.account != "" {
				p.ID = config.AccountSourcePrefix + p.ID
			}
			var inner model.BaseChatModel
			var err error
			if tc.responses {
				p.APIMode = config.APIModeResponses
				if tc.builtins {
					p.BuiltinTools = []map[string]any{{"type": "web_search"}}
				}
				inner, err = newResponsesModelWithClient(p, client)
			} else {
				var sdk *openaiModel.ChatModel
				sdk, err = openaiModel.NewChatModel(t.Context(), &openaiModel.ChatModelConfig{BaseURL: p.BaseURL, Model: p.Model, HTTPClient: client})
				inner = &exclusiveContentModel{inner: sdk}
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := make(chan CallRecord, 1)
			var record Recorder
			if !tc.noRecorder {
				record = func(call CallRecord) { calls <- call }
			}
			m := wrap(inner, "worker", p, "", 128, record).(*recordingModel)
			if tc.account != "" {
				source := &AccountSource{catalogGroup: tc.account}
				source.SetCapabilities(&SourceCapabilities{
					Authorized: true, Available: true,
					Capabilities: map[string]RoleCapability{
						"conversation": {Supported: true, Available: true, Endpoints: []string{p.APIMode}},
					},
				})
				m.roleSource = func() *AccountSource { return source }
				// Availability alone does not negotiate the extension. This
				// worker emits only its standard local function declaration.
				m.gatewayToolEvents = func() bool { return true }
			}
			tools := model.WithTools([]*schema.ToolInfo{{Name: "inspect", Desc: "Inspect the supplied fixture."}})
			observed := make(chan BuiltinToolEvent, 1)
			if tc.noRecorder {
				ctx = WithBuiltinToolObserver(ctx, func(event BuiltinToolEvent) { observed <- event })
			}
			stream, err := m.Stream(ctx, []*schema.Message{schema.UserMessage("fixture request")}, tools)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			msg, err := stream.Recv()
			if err != nil || msg.Content != "partial fixture text" {
				t.Fatalf("the reset must follow decoded content: msg=%+v error=%v", msg, err)
			}
			close(allowReset)
			for err == nil {
				_, err = stream.Recv()
			}
			var grant interface{ WorkerStreamRetryable() bool }
			retry := errors.As(err, &grant) && grant.WorkerStreamRetryable()
			if errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "INTERNAL_ERROR; received from peer") ||
				IsPeerHTTP2InternalReset(err) == tc.spoof || isBackoffFailure(err) == tc.spoof || retry != tc.wantRetry {
				t.Fatalf("wire error=%v shared backoff=%v worker retry=%v, want %v", err, isBackoffFailure(err), retry, tc.wantRetry)
			}
			if tc.stopAfterRead && !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatal("the fixture did not cancel after observing the wire failure")
			}
			if tc.noRecorder {
				select {
				case event := <-observed:
					if event.Type != "web_search_call" {
						t.Fatalf("caller observed the wrong hosted receipt: %+v", event)
					}
				default:
					t.Fatal("the recovery fence replaced the caller's hosted tool observer")
				}
				return
			}
			call := <-calls
			if call.Err == nil || call.OutputChars != len(msg.Content) || !strings.Contains(call.Err.Error(), requestID) ||
				(tc.hostedReceipt && len(call.BuiltinTools) != 1) ||
				!strings.Contains(call.Err.Error(), "INTERNAL_ERROR; received from peer") ||
				strings.Contains(call.Err.Error(), msg.Content) {
				t.Fatalf("call lost the real reset evidence: %+v", call)
			}
		})
	}
}

// Order Stop between the transport observing the RST_STREAM frame and the
// model decoder processing that evidence. The fixture still reads real TLS.
type stopAfterWireReset struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b stopAfterWireReset) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if IsPeerHTTP2InternalReset(tagPeerHTTP2Reset(err)) {
		b.cancel()
	}
	return n, err
}

func TestPeerResetParserOnlyTagsTheExactWireError(t *testing.T) {
	if tagPeerHTTP2Reset(nil) != nil {
		t.Fatal("a successful read became a transport failure")
	}
	for _, message := range []string{
		"stream error: stream ID 1; PROTOCOL_ERROR; received from peer",
		"stream error: stream ID 1; INTERNAL_ERROR",
		"failure after stream error: stream ID 1; INTERNAL_ERROR; received from peer",
		"stream error: stream ID #1; INTERNAL_ERROR; received from peer",
		"stream error: stream ID 0; INTERNAL_ERROR; received from peer",
		"stream error: stream ID 2147483648; INTERNAL_ERROR; received from peer",
		"stream error: stream ID 001; INTERNAL_ERROR; received from peer",
	} {
		original := errors.New(message)
		if err := tagPeerHTTP2Reset(original); err != original || IsPeerHTTP2InternalReset(err) {
			t.Fatalf("unrelated error gained a retry type: %q", err)
		}
	}
	original := errors.New("stream error: stream ID 1; INTERNAL_ERROR; received from peer")
	wire := tagPeerHTTP2Reset(original)
	hosted := &HostedToolStreamError{cause: wire, Interrupted: true}
	if !errors.Is(wire, original) || !IsPeerHTTP2InternalReset(wire) || grantWorkerStreamReset(hosted) != hosted {
		t.Fatal("wire reset lost its cause or granted retry after hosted dispatch")
	}
}

func TestWorkerResetRequiresARecognizedToolSurface(t *testing.T) {
	plain := &recordingModel{agentID: "worker", providerID: "fixture", inner: &exclusiveContentModel{}}
	if !plain.canRetryWorkerStream(t.Context()) {
		t.Fatal("the configured Chat adapter lost its retry eligibility")
	}
	negotiated := context.WithValue(t.Context(), gatewayToolObserverKey{}, func(GatewayToolLifecycle) {})
	if plain.canRetryWorkerStream(negotiated) {
		t.Fatal("a negotiated hosted event stream acquired a worker retry")
	}
	plain.providerID = config.AccountSourcePrefix + "unknown"
	if plain.canRetryWorkerStream(t.Context()) {
		t.Fatal("an unbound account acquired a worker retry")
	}
	plain.providerID, plain.inner = "fixture", nil
	if plain.canRetryWorkerStream(t.Context()) {
		t.Fatal("an unknown wire adapter acquired a worker retry")
	}
}

func TestGatewayWorkerResetRequiresItsBoundDirectResponsesSource(t *testing.T) {
	cfg := config.Default()
	cfg.Product.Mode = config.ProductModeLocal
	pool := New(cfg)
	source := accountSourceFor(t, "https://gateway.invalid", "fixture-token")
	source.SetCatalogGroup("original")
	source.SetCapabilities(roleManifest("conversation", config.APIModeResponses, true))
	pool.SetLocalAccountSources([]*AccountSource{source})

	workerModel := func() *recordingModel {
		t.Helper()
		build, err := pool.ModelBuilder(t.Context(), source.ID(), "server-model", "", func(CallRecord) {})
		if err != nil {
			t.Fatal(err)
		}
		bound, ok := build("inspector", "worker-id").(*recordingModel)
		if !ok {
			t.Fatal("the worker lost its provider call boundary")
		}
		if _, ok := bound.inner.(*responsesModel); !ok {
			t.Fatalf("the worker lost its negotiated Responses adapter: %T", bound.inner)
		}
		return bound
	}
	bound := workerModel()
	if bound.roleSource() != source || !bound.canRetryWorkerStream(t.Context()) {
		t.Fatal("the production model builder lost the direct source's retry eligibility")
	}

	// A replacement preset can share the origin, model, credential and public
	// source ID, yet still admit hosted work. It must not inherit this grant.
	replacement := accountSourceFor(t, "https://gateway.invalid", "fixture-token")
	replacement.SetCatalogGroup("third_party")
	replacement.SetCapabilities(roleManifest("conversation", config.APIModeResponses, true))
	pool.SetLocalAccountSources([]*AccountSource{replacement})
	if bound.canRetryWorkerStream(t.Context()) {
		t.Fatal("the original binding kept its retry eligibility after source replacement")
	}
	if bound := workerModel(); bound.roleSource() != replacement || bound.canRetryWorkerStream(t.Context()) {
		t.Fatal("a new worker on the replacement preset inherited a direct-source retry")
	}
}
