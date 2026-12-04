package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

func TestGraphNativeSchemaSeparatesNewFactsFromEdits(t *testing.T) {
	doc := graphSemanticDraftSchema([]graphSemanticSource{{Seq: 11}, {Seq: 19}})
	proposals, _ := doc.Properties.Get("proposals")
	draft := proposals.Items
	round, _ := draft.Properties.Get("source")
	if !slices.Equal(round.Enum, []any{int64(11), int64(19)}) || !slices.Contains(draft.Required, "source") {
		t.Fatalf("a multi-round draft must select one offered round: %+v", round)
	}
	facts, _ := draft.Properties.Get("facts")
	edits, _ := draft.Properties.Get("link_edits")
	replacement, _ := edits.Items.Properties.Get("replacement")
	fact, _ := facts.Items.Properties.Get("rel")
	if _, editField := facts.Items.Properties.Get("status"); editField || fact.MinLength == nil || *fact.MinLength != 1 ||
		!slices.Contains(facts.Items.Required, "rel") || !slices.Contains(replacement.Required, "citations") {
		t.Fatal("new facts need a predicate and exact proof, and cannot edit an earlier finding")
	}
	for _, relation := range []*jsonschema.Schema{facts.Items, replacement} {
		for _, role := range []string{"from", "to"} {
			endpoint, _ := relation.Properties.Get(role)
			if endpoint.Ref != "#/$defs/"+graphSemanticEndpointDefinition {
				t.Fatalf("%s is missing the shared catalog constraint", role)
			}
		}
	}
	citations := doc.Definitions[graphSemanticCitationDefinition]
	if len(citations.Items.AnyOf) != 2 || !slices.Equal(citations.Items.Required, []string{"source_ref"}) {
		t.Fatal("a citation must select its source and can use a passage without copying the quote")
	}
	subjects, _ := draft.Properties.Get("subjects")
	if len(subjects.Items.AnyOf) != 2 ||
		subjects.Items.AnyOf[0].Ref != "#/$defs/"+graphSemanticSubjectDefinition ||
		!slices.Equal(subjects.Items.AnyOf[1].Required, []string{"id", "version", "citations"}) {
		t.Fatal("a new lead and a versioned subject correction need distinct shapes")
	}
	single, _ := graphSemanticDraftSchema([]graphSemanticSource{{Seq: 11}}).Properties.Get("proposals")
	if slices.Contains(single.Items.Required, "source") {
		t.Fatal("the only offered round supplies its own identity")
	}
	reviews, _ := graphSemanticReviewSchema([]graphReviewCandidate{{ID: 3}, {ID: 5}}).Properties.Get("reviews")
	id, _ := reviews.Items.Properties.Get("id")
	verdict, _ := reviews.Items.Properties.Get("verdict")
	if *reviews.MinItems != 2 || *reviews.MaxItems != 2 || !slices.Equal(id.Enum, []any{3, 5}) ||
		!slices.Equal(verdict.Enum, []any{"supported", "unsupported"}) {
		t.Fatal("the verifier should decide all of the exact offered candidates")
	}
}

func TestGraphNativeSchemaUsesTheCatalogIdentityAndPublicFields(t *testing.T) {
	definitions := graphSemanticCatalogDefinitions()
	branches := definitions[graphSemanticEndpointDefinition].AnyOf
	if len(branches) != len(graph.MustDefault().Kinds) {
		t.Fatal("the writer and native format must offer the same kinds")
	}
	kinds := make(map[string]*jsonschema.Schema)
	for _, branch := range branches {
		kind, _ := branch.Properties.Get("kind")
		attrs, _ := branch.Properties.Get("attrs")
		attributeDefinition := "attrs_" + kind.Enum[0].(string)
		if attrs.Ref != "#/$defs/"+attributeDefinition {
			t.Fatal("the endpoint must reference the public fields of its own kind")
		}
		kinds[kind.Enum[0].(string)] = definitions[attributeDefinition]
	}
	address := kinds["address"]
	if _, wrong := address.Properties.Get("name"); wrong || !slices.Equal(address.Required, []string{"address"}) {
		t.Fatal("an address needs its catalog identity field")
	}
	asset := kinds["asset"]
	port, _ := asset.Properties.Get("port")
	if port.Type != "integer" || !slices.Equal(asset.Required, []string{"ip", "port"}) {
		t.Fatal("composite identity must retain its required parts and types")
	}
	person := kinds["person"]
	email, _ := person.Properties.Get("email")
	if email.Type != "array" || len(person.AnyOf) != 2 {
		t.Fatal("alternative identity fields and array types did not survive")
	}
	otherName, _ := kinds["other"].Properties.Get("name")
	accountName, _ := kinds["account"].Properties.Get("name")
	if _, secret := kinds["repo"].Properties.Get("credential"); secret ||
		otherName.Pattern == "" || accountName.Pattern == otherName.Pattern {
		t.Fatal("the schema must omit secrets and express the name restrictions")
	}
}

func TestGraphNativeSchemaKeepsDraftRepairLocalToTheRejectedItem(t *testing.T) {
	for _, tc := range []struct {
		name    string
		repair  graphReviewRepairRequest
		allowed []string
	}{
		{"new fact", graphReviewRepairRequest{Section: "facts", Fact: &graphSemanticFact{}}, []string{"facts"}},
		{"legacy edit", graphReviewRepairRequest{Section: "facts", Fact: &graphSemanticFact{ID: "offered"}}, []string{"facts", "link_edits"}},
		{"versioned edit", graphReviewRepairRequest{Section: "link_edits", Edit: &graphSemanticLinkEdit{}}, []string{"link_edits"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := graphSemanticDraftSchema([]graphSemanticSource{{Seq: 9, Repair: &tc.repair}})
			proposals, _ := doc.Properties.Get("proposals")
			draft := proposals.Items
			for _, section := range []string{"facts", "link_edits", "subjects", "todos"} {
				items, offered := draft.Properties.Get(section)
				if offered != slices.Contains(tc.allowed, section) || offered && (items.MaxItems == nil || *items.MaxItems != 1) {
					t.Fatalf("repair has the wrong schema for %s", section)
				}
			}
			if doc.Definitions[graphSemanticSubjectDefinition] != nil {
				t.Fatal("a relationship repair cannot create a standalone subject")
			}
		})
	}
}

func TestGraphNativeDraftCitesOnlyOfferedWindows(t *testing.T) {
	sources := []graphSemanticSource{
		{Seq: 12, Text: "Register opened.", Evidence: []graphSemanticPassage{
			{Seq: 8, Text: "Primary result."}, {Seq: -8, Text: "Its later scope."}, {Text: "Missing origin."},
		}},
		{Seq: 20, Prior: []graphSemanticPassage{{Seq: 12, Text: "Register opened."}, {Seq: 14, Text: "Earlier notice."}, {Seq: 17}}},
	}
	for _, tc := range []struct {
		rounds []graphSemanticSource
		want   []any
	}{
		{rounds: sources, want: []any{int64(-8), int64(8), int64(12), int64(14)}},
		{rounds: sources[:1], want: []any{int64(-8), int64(8), int64(12)}},
	} {
		doc := graphSemanticDraftSchema(tc.rounds)
		ref, _ := doc.Definitions[graphSemanticCitationDefinition].Items.Properties.Get("source_ref")
		if !slices.Equal(ref.Enum, tc.want) {
			t.Fatalf("source handles = %v, want %v", ref.Enum, tc.want)
		}
	}
}

func TestGraphNativeSchemaFallbackKeepsTheSameModelAndRemembersTheRejection(t *testing.T) {
	var calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Model     string          `json:"model"`
			Text      json.RawMessage `json:"text"`
			Reasoning json.RawMessage `json:"reasoning"`
		}
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil || wire.Model != "fixture" || len(wire.Reasoning) == 0 {
			t.Errorf("the optional format must preserve the selected model and reasoning: %+v, %v", wire, err)
			http.Error(w, "fixture refused", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if n := calls.Add(1); n == 1 {
			var native struct {
				Format struct{ Schema jsonschema.Schema }
			}
			if err := json.Unmarshal(wire.Text, &native); err != nil {
				t.Errorf("first call did not request the native format: %v", err)
				http.Error(w, "invalid native format", http.StatusBadRequest)
				return
			}
			citations := native.Format.Schema.Definitions[graphSemanticCitationDefinition]
			if citations == nil || citations.Items == nil {
				t.Error("actual native format omitted citations")
				http.Error(w, "invalid native citations", http.StatusBadRequest)
				return
			}
			ref, _ := citations.Items.Properties.Get("source_ref")
			if ref == nil || !slices.Equal(ref.Enum, []any{float64(-7), float64(9)}) {
				t.Errorf("the actual native request did not constrain evidence handles: %+v", ref)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported response format","type":"invalid_request_error","param":"text.format","code":"unsupported_parameter"}}`))
			return
		}
		if len(wire.Text) > 0 {
			t.Error("an explicit format rejection must disable it for the rest of this run")
		}
		_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"proposals\":[]}"}]}]}`))
	}))
	t.Cleanup(endpoint.Close)
	cfg := config.Default()
	cfg.Models.Providers = []config.Provider{{ID: "schema-fixture", BaseURL: endpoint.URL, Model: "fixture", APIMode: config.APIModeResponses}}
	cfg.Models.Default = "schema-fixture"
	builder, err := provider.New(cfg).AuxiliaryModelBuilder(t.Context(), "schema-fixture", "fixture", config.ReasoningLow, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx := context.WithValue(deadline, graphSemanticFormatKey{}, &graphSemanticFormat{})
	chat := builder("fixture", "fixture")
	input := []*schema.Message{schema.UserMessage("The archive was inspected.")}
	sources := []graphSemanticSource{{Seq: 9, Text: "The archive was inspected.", Evidence: []graphSemanticPassage{{Seq: -7, Text: "Original ending."}}}}
	for i := 0; i < 2; i++ {
		out, err := generateGraphSemanticJSON(ctx, chat, "work_graph_proposals", graphSemanticDraftSchema(sources), input)
		if err != nil || out.Content != `{"proposals":[]}` {
			t.Fatalf("same-route fallback failed: %v, %v", out, err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected native-format retries: %d requests", calls.Load())
	}
}

func TestGraphEnrichmentUsesTheExplicitThinkingLevelOfItsTurn(t *testing.T) {
	for _, tc := range []struct {
		name, chosen, expected string
	}{
		{"auxiliary default", config.ReasoningDefault, config.DefaultAuxiliaryReasoning},
		{"explicit thinking off", config.ReasoningNone, config.ReasoningNone},
		{"explicit medium", config.ReasoningMedium, config.ReasoningMedium},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req struct {
					Stream    bool `json:"stream"`
					Reasoning struct {
						Effort string `json:"effort"`
					} `json:"reasoning"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Stream || req.Reasoning.Effort != tc.expected {
					t.Errorf("enrichment sent reasoning %q, expected %q: %v", req.Reasoning.Effort, tc.expected, err)
					http.Error(w, "fixture refused", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"proposals\":[]}"}]}]}`))
			}))
			t.Cleanup(endpoint.Close)
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Models.Providers = []config.Provider{{
				ID: "thinking-fixture", BaseURL: endpoint.URL, Model: "fixture", APIMode: config.APIModeResponses,
			}}
			e.pool = provider.New(e.cfg)
			thread, err := e.CreateThread("Archive review", "thinking-fixture", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetThreadReasoning(thread.ID, tc.chosen); err != nil {
				t.Fatal(err)
			}
			old := saveGraphReplaySource(t, e, thread.ID, "Review the archive.", store.TurnDone)
			replayFixtureEvent(t, e, old, store.Event{Kind: "done", Text: "The archive was checked."})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			if finished.Status != store.TurnDone || finished.ReasoningEffort != tc.chosen || calls.Load() != 1 {
				t.Fatalf("turn did not keep its selected level: status=%s effort=%q calls=%d error=%q",
					finished.Status, finished.ReasoningEffort, calls.Load(), finished.Error)
			}
		})
	}
}
