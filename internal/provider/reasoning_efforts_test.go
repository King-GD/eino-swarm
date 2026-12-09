package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

func TestCatalogReasoningEffortsKeepUnknownAndEmptySeparate(t *testing.T) {
	cat, err := ParseCatalog([]byte(`{"data":[
		{"id":"explicit","reasoning_efforts":["high","none","none","future-level"]},
		{"id":"default-only","reasoning_efforts":[]},
		{"id":"legacy"},
		{"id":"null","reasoning_efforts":null},
		{"id":"malformed","reasoning_efforts":[null]},
		{"id":"scalar","reasoning_efforts":"none"},
		{"id":"noncanonical","reasoning_efforts":[" none","high"]},
		{"id":"duplicate","reasoning_efforts":["none"]},
		{"id":"duplicate","reasoning_efforts":["high"]},
		{"id":"embedding","model_type":"embedding","reasoning_efforts":["none"]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"explicit": {"none", "high"}, "default-only": {}}
	if got := cat.Conversational().ReasoningEfforts; !reflect.DeepEqual(got, want) {
		t.Fatalf("conversation metadata = %#v, want %#v", got, want)
	}
}

func TestConversationReasoningHonorsUpdatedAccountRoute(t *testing.T) {
	endpoint, requests := defaultReasoningEndpoint(t, config.APIModeChatCompletions)
	cfg := loadDefaultReasoningFixture(t, endpoint.URL, config.APIModeChatCompletions, config.ReasoningNone, false)
	pool := New(cfg)
	const sourceID = "gateway:reasoning-fixture"
	publish := func(efforts []string) {
		t.Helper()
		source, err := NewAccountSource(sourceID, "Server", endpoint.URL+"/v1", "test-only", Catalog{
			Names: []string{"fixture"}, ReasoningEfforts: map[string][]string{"fixture": efforts},
		})
		if err != nil {
			t.Fatal(err)
		}
		pool.SetAccountSource(source)
	}
	publish([]string{"none", "high"})
	send := func(wantEffort string, explicit string) {
		t.Helper()
		builder, err := pool.ConversationModelBuilder(t.Context(), sourceID, "fixture", explicit, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := builder("manager", "manager").Generate(t.Context(), []*schema.Message{schema.UserMessage("Reply.")}); err != nil {
			t.Fatal(err)
		}
		body := <-requests
		if wantEffort == "" && body.Effort != nil || wantEffort != "" && (body.Effort == nil || *body.Effort != wantEffort) {
			t.Fatalf("effort on wire = %+v, want %q", body.Effort, wantEffort)
		}
	}
	send("none", "none")
	revision := pool.CatalogRevision()
	publish([]string{"high"})
	if pool.CatalogRevision() == revision {
		t.Fatal("same-name route update did not advance the catalog revision")
	}
	if _, err := pool.ConversationModelBuilder(t.Context(), sourceID, "fixture", "none", nil); !errors.Is(err, ErrReasoningEffortUnsupported) {
		t.Fatalf("stale explicit choice: %v", err)
	}
	if _, err := pool.ResumeModelBuilder(t.Context(), sourceID, "fixture", "none", nil); !errors.Is(err, ErrReasoningEffortUnsupported) {
		t.Fatalf("stale durable choice: %v", err)
	}
	send("", "")
	send("high", "high")
	publish(nil)
	send("none", "none")
}

func TestResponsesThinkingOffChecksTheWireEvenWhenAdvertised(t *testing.T) {
	for _, tc := range []struct {
		name, item, usage, delta string
	}{
		{name: "no thinking"},
		{name: "reasoning text", item: `,{"id":"thought","type":"reasoning","summary":[{"type":"summary_text","text":"thought"}]}`,
			delta: `{"type":"response.reasoning_summary_text.delta","delta":"thought"}`},
		{name: "tokens only", usage: `,"output_tokens_details":{"reasoning_tokens":2}`},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					var req defaultReasoningRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || r.URL.Path != "/v1/responses" ||
						req.Stream != stream || req.Reasoning == nil || req.Reasoning.Effort == nil || *req.Reasoning.Effort != "none" || req.Reasoning.Summary != nil {
						t.Errorf("thinking off request: %+v, %v", req, err)
					}
					response := `{"id":"id","status":"completed","output":[{"id":"m","type":"message","role":"assistant","content":[{"type":"output_text","text":"result"}]}` +
						tc.item + `],"usage":{"input_tokens":1,"output_tokens":3,"total_tokens":4` + tc.usage + `}}`
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						if tc.delta != "" {
							fmt.Fprintf(w, "data: %s\n\n", tc.delta)
						}
						fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":%s}\n\n", response)
						return
					}
					fmt.Fprint(w, response)
				}))
				defer srv.Close()
				cfg := loadDefaultReasoningFixture(t, srv.URL, config.APIModeResponses, "", true)
				cfg.Models.Providers[0].ModelReasoningEfforts = map[string][]string{"fixture": {"none"}}
				builder, err := New(cfg).ConversationModelBuilder(t.Context(), "", "", "none", nil)
				if err != nil {
					t.Fatal(err)
				}
				model := builder("manager", "manager")
				in := []*schema.Message{schema.UserMessage("Reply.")}
				if stream {
					reader, streamErr := model.Stream(t.Context(), in)
					if streamErr != nil {
						t.Fatal(streamErr)
					}
					_, err = responsesReadAll(t, reader)
				} else {
					_, err = model.Generate(t.Context(), in)
				}
				if tc.name == "no thinking" && err != nil || tc.name != "no thinking" && !errors.Is(err, errThinkingOffIgnored) {
					t.Fatalf("wire check = %v", err)
				}
				if calls.Load() != 1 {
					t.Fatalf("thinking off requests = %d, want 1", calls.Load())
				}
			})
		}
	}
}
