package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestBasicGraphShowsSubjectsWhileRelationshipsRunAndRetriesOnlyRelationships(t *testing.T) {
	const original = "Anchor Studio supplies Beacon Works."
	var subjectCalls, relationCalls, advancedCalls atomic.Int32
	relationEntered := make(chan struct{})
	allowFailure := make(chan struct{})
	release := sync.OnceFunc(func() { close(allowFailure) })
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if !decodeBasicGraphRequest(t, w, r, &req) {
			return
		}
		switch prompt := req.Messages[0].Content; {
		case strings.HasPrefix(prompt, graphStageSubjectPrompt):
			subjectCalls.Add(1)
			if req.Messages[1].Content != original {
				t.Error("subject extraction must use the original excerpt")
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"subjects":[{"kind":"company","attrs":{"name":"Anchor Studio"},"quote":"Anchor Studio"},{"kind":"company","attrs":{"name":"Beacon Works"},"quote":"Beacon Works"}]}`}, "stop")
		case strings.HasPrefix(prompt, graphStageLinkPrompt):
			var offered graphStageLinkInput
			if err := json.Unmarshal([]byte(req.Messages[1].Content), &offered); err != nil || offered.Text != original ||
				len(offered.Subjects) != 2 || offered.Subjects[0].Name != "Anchor Studio" || offered.Subjects[1].Name != "Beacon Works" {
				t.Errorf("relationship request skipped the durable subject options: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if relationCalls.Add(1) == 1 {
				close(relationEntered)
				select {
				case <-allowFailure:
				case <-r.Context().Done():
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"links":[`}, "length")
				return
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"links":[{"from":"s1","to":"s2","rel":"supplies","quote":"Anchor Studio supplies Beacon Works."}]}`}, "stop")
		case strings.HasPrefix(prompt, graphSemanticPrompt):
			advancedCalls.Add(1)
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{})
		default:
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	t.Cleanup(release)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	thread, err := e.CreateThread("Read independent entities", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Read the supplier record", store.TurnDone)
	event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
	job, err := e.EnrichGraphBasic(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-relationEntered:
	case <-time.After(5 * time.Second):
		t.Fatalf("did not start relationship request: %+v", waitForTurn(t, e, job.ID))
	}
	view := readBasicGraph(t, e, thread.ID)
	if len(view.Subjects) != 2 || len(view.Links) != 0 {
		t.Fatalf("confirmed subjects must be visible before the relationship request completes: %+v", view)
	}
	for _, item := range view.Subjects {
		if len(item.Evidence) != 1 || item.Evidence[0].TurnID != source.ID || item.Evidence[0].Seq != event.Seq || item.Evidence[0].Span == nil {
			t.Fatalf("each subject must retain its own original citation: %+v", item)
		}
	}
	release()
	if done := waitForTurn(t, e, job.ID); done.Status != store.TurnError {
		t.Fatalf("relationship truncation must remain visible as an incomplete run: %+v", done)
	}
	waitSettled(t, e, thread.ID)
	if after := readBasicGraph(t, e, thread.ID); after.Revision != view.Revision || len(after.Subjects) != 2 || len(after.Links) != 0 {
		t.Fatalf("relationship failure changed the completed subject stage: %+v", after)
	}
	retry := runBasicGraph(t, e, thread.ID)
	if retry.Status != store.TurnDone || retry.GraphReplayMode != graphReplayBasic || subjectCalls.Load() != 1 || relationCalls.Load() != 2 {
		t.Fatalf("retry regenerated subjects or did not finish: %+v, subjects=%d links=%d", retry, subjectCalls.Load(), relationCalls.Load())
	}
	view = readBasicGraph(t, e, thread.ID)
	if len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].Rel != "supplies" || len(view.Links[0].Evidence) != 1 ||
		view.Links[0].Evidence[0].Seq != event.Seq {
		t.Fatalf("retry must link only committed nodes to the original source: %+v", view)
	}
	if again := runBasicGraph(t, e, thread.ID); again.Status != store.TurnDone || relationCalls.Load() != 2 ||
		readBasicGraph(t, e, thread.ID).Revision != view.Revision {
		t.Fatalf("completed original source replayed: %+v", again)
	}
	advanced, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitForTurn(t, e, advanced.ID); done.Status != store.TurnDone || advancedCalls.Load() != 1 {
		t.Fatalf("basic enrichment marked advanced enrichment complete: %+v, calls=%d", done, advancedCalls.Load())
	}
	waitSettled(t, e, thread.ID)
}

func TestBasicGraphKeepsStandaloneRepositoryAndRecordsNoRelationship(t *testing.T) {
	const original = "The repository harbor/receipts and the company Bay Repair are separately listed in the inventory."
	var calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if !decodeBasicGraphRequest(t, w, r, &req) {
			return
		}
		calls.Add(1)
		switch prompt := req.Messages[0].Content; {
		case strings.HasPrefix(prompt, graphStageSubjectPrompt):
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"subjects":[{"kind":"repo","attrs":{"url":"harbor/receipts"},"quote":"harbor/receipts"},{"kind":"company","attrs":{"name":"Bay Repair"},"quote":"Bay Repair"}]}`}, "stop")
		case strings.HasPrefix(prompt, graphStageLinkPrompt):
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"links":[]}`}, "stop")
		default:
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	thread, err := e.CreateThread("Read independent entries", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Read the inventory", store.TurnDone)
	replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone {
		t.Fatalf("valid independent entries failed: %+v", done)
	}
	view := readBasicGraph(t, e, thread.ID)
	if len(view.Subjects) != 2 || len(view.Links) != 0 {
		t.Fatalf("a shared text does not require a relationship: %+v", view)
	}
	for _, subject := range view.Subjects {
		if subject.Kind == "repo" && (subject.Attrs["path"] != "harbor/receipts" || subject.Attrs["url"] != nil) {
			t.Fatalf("the path must be preserved without inventing a host: %+v", subject)
		}
	}
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone || calls.Load() != 2 {
		t.Fatalf("an empty, successful relationship stage must have a receipt: %+v, calls=%d", done, calls.Load())
	}
}

func TestBasicGraphUsesGroundedAliasAndNeverAttachesAnUnrelatedQuote(t *testing.T) {
	const original = "Old Harbor Cooperative (called Harbor Crew in this note) uses Folio Works. Harbor Crew supplied Folio Works. Pallet Yard is a listed company. The package label is collectible."
	var subjectCalls, relationCalls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if !decodeBasicGraphRequest(t, w, r, &req) {
			return
		}
		switch prompt := req.Messages[0].Content; {
		case strings.HasPrefix(prompt, graphStageSubjectPrompt):
			// A repair is allowed to provide only the missing entity. Previously
			// written siblings still belong to this round and remain link options.
			draft := []graphStageSubject{{Kind: "company", Attrs: map[string]any{"name": "Pallet Yard"}, Quote: "Pallet Yard is a listed company."}}
			if subjectCalls.Add(1) == 1 {
				draft[0].Quote = "Pallet Yard is a disputed company."
				draft = append(draft,
					graphStageSubject{Kind: "company", Attrs: map[string]any{"name": "Old Harbor Cooperative"}, Quote: "Old Harbor Cooperative"},
					graphStageSubject{Kind: "company", Attrs: map[string]any{"name": "Folio Works"}, Quote: "Harbor Crew supplied Folio Works."},
				)
			}
			writeBasicGraphResponse(t, w, req, map[string]any{"subjects": draft})
		case strings.HasPrefix(prompt, graphStageLinkPrompt):
			var input graphStageLinkInput
			if err := json.Unmarshal([]byte(req.Messages[1].Content), &input); err != nil || len(input.Subjects) < 2 {
				t.Errorf("missing stored choices: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			links := []graphStageLink{{From: "s2", To: "s1", Rel: "supplied", Quote: "Harbor Crew supplied Folio Works."}}
			if relationCalls.Add(1) == 1 {
				links = append(links,
					graphStageLink{From: "s1", To: "s2", Rel: "owns", Quote: "The package label is collectible."},
					graphStageLink{From: "unknown", To: "s1", Rel: "supplied", Quote: "Harbor Crew supplied Folio Works."},
				)
			} else if len(input.Subjects) != 3 || input.Subjects[0].Name != "Folio Works" || input.Subjects[1].Name != "Old Harbor Cooperative" || input.Subjects[2].Name != "Pallet Yard" {
				t.Errorf("retry lost previously committed subjects: %+v", input.Subjects)
			}
			writeBasicGraphResponse(t, w, req, map[string]any{"links": links})
		default:
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	thread, err := e.CreateThread("Read the shipment inventory", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Read the shipment inventory", store.TurnDone)
	event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnError ||
		!strings.Contains(done.Error, "refused 1 subject") || !strings.Contains(done.Error, "refused 1 relationship") {
		t.Fatalf("the invented quotation and unknown handle must remain retryable: %+v", done)
	}
	partial := readBasicGraph(t, e, thread.ID)
	if len(partial.Subjects) != 2 || len(partial.Links) != 1 || partial.Links[0].Rel != "supplied" ||
		len(partial.Links[0].Evidence) != 1 || partial.Links[0].Evidence[0].Seq != event.Seq {
		t.Fatalf("only the alias-backed relationship should be written: %+v", partial)
	}
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone || subjectCalls.Load() != 2 || relationCalls.Load() != 2 {
		t.Fatalf("retry must complete only the missing items: %+v, subjects=%d links=%d", done, subjectCalls.Load(), relationCalls.Load())
	}
	complete := readBasicGraph(t, e, thread.ID)
	if len(complete.Subjects) != 3 || len(complete.Links) != 1 || complete.Links[0].ID != partial.Links[0].ID ||
		complete.Revision != partial.Revision+3 || len(complete.Links[0].Evidence) != 1 {
		t.Fatalf("retry must add one subject and two stage receipts without duplicating an earlier item: %+v", complete)
	}
}

func TestBasicGraphFinishesOnlyOnAnExplicitEmptySubjectList(t *testing.T) {
	const original = "The unlabelled materials were counted."
	for _, test := range []struct {
		name, body, status string
		calls              int32
	}{
		{name: "empty list completes", body: `{"subjects":[]}`, status: store.TurnDone, calls: 1},
		{name: "missing list stays retryable", body: `{}`, status: store.TurnError, calls: 2},
		{name: "malformed reply stays retryable", body: `{"subjects":[`, status: store.TurnError, calls: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req scheduleCompletionRequest
				if !decodeBasicGraphRequest(t, w, r, &req) {
					return
				}
				calls.Add(1)
				if !strings.HasPrefix(req.Messages[0].Content, graphStageSubjectPrompt) || req.Messages[1].Content != original {
					t.Error("an empty or malformed subject reply cannot lead to relationship extraction")
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": test.body}, "stop")
			}))
			t.Cleanup(endpoint.Close)
			e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
			thread, err := e.CreateThread("Read an unlabelled count", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Read the count", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
			for range 2 {
				if status := runBasicGraph(t, e, thread.ID).Status; status != test.status {
					t.Fatalf("recorded %s, want %s", status, test.status)
				}
			}
			view := readBasicGraph(t, e, thread.ID)
			if calls.Load() != test.calls || len(view.Subjects)+len(view.Links) != 0 {
				t.Fatalf("unexpected model calls or graph: %d, %+v", calls.Load(), view)
			}
		})
	}
}

func TestBasicGraphRelationQuoteIdentifiesTwoDistinctEndpoints(t *testing.T) {
	for _, test := range []struct {
		name, text  string
		from, to    []string
		wantSupport bool
	}{
		{name: "both explicit", text: "Harbor Lab supplies Bay Repair.", from: []string{"harbor lab"}, to: []string{"bay repair"}, wantSupport: true},
		{name: "one endpoint", text: "Harbor Lab supplied the equipment.", from: []string{"harbor lab"}, to: []string{"bay repair"}},
		{name: "identifier fragment", text: "TrueHarbor Lab supplies Bay Repair.", from: []string{"harbor lab"}, to: []string{"bay repair"}},
		{name: "nested URL not a separate domain mention", text: "Read https://north.example/help.", from: []string{"https://north.example/help"}, to: []string{"north.example"}},
		{name: "URL and domain independently named", text: "https://north.example/help is hosted on north.example.", from: []string{"https://north.example/help"}, to: []string{"north.example"}, wantSupport: true},
		{name: "CJK names need no spaces", text: "青石公司向沿海仓库供货。", from: []string{"青石公司"}, to: []string{"沿海仓库"}, wantSupport: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := graphStageMentionsBoth(test.text, test.from, test.to); got != test.wantSupport {
				t.Fatalf("support = %v, want %v", got, test.wantSupport)
			}
		})
	}
}

func writeBasicGraphResponse(t *testing.T, w http.ResponseWriter, req scheduleCompletionRequest, body any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Errorf("encode model response: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	writeContextFlowReply(w, req.Stream, map[string]any{"content": string(raw)}, "stop")
}

func decodeBasicGraphRequest(t *testing.T, w http.ResponseWriter, r *http.Request, req *scheduleCompletionRequest) bool {
	t.Helper()
	if err := json.NewDecoder(r.Body).Decode(req); err != nil || len(req.Messages) != 2 || len(req.Tools) != 0 || req.ToolChoice != "none" {
		t.Errorf("invalid two-stage request: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

func runBasicGraph(t *testing.T, e *Engine, owner string) *store.Turn {
	t.Helper()
	job, err := e.EnrichGraphBasic(owner)
	if err != nil {
		t.Fatal(err)
	}
	done := waitForTurn(t, e, job.ID)
	waitSettled(t, e, owner)
	return done
}

func readBasicGraph(t *testing.T, e *Engine, owner string) store.GraphView {
	t.Helper()
	view, err := e.ReadThreadGraph(t.Context(), owner, store.GraphQuery{All: true, Limit: -1})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestBasicGraphAbstainsOnUnsupportedIdentitiesAndRelationshipEvidence(t *testing.T) {
	const original = "Catalog: *.example.org. North Lab maintains edge.example.org. It also maintains the spare."
	for _, tc := range []struct {
		name      string
		wantLinks int
	}{
		{"no supported links", 0},
		{"supported sibling", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req scheduleCompletionRequest
				if !decodeBasicGraphRequest(t, w, r, &req) {
					return
				}
				calls.Add(1)
				switch prompt := req.Messages[0].Content; {
				case strings.HasPrefix(prompt, graphStageSubjectPrompt):
					writeBasicGraphResponse(t, w, req, map[string]any{"subjects": []graphStageSubject{
						{Kind: "domain", Attrs: map[string]any{"domain": "*.example.org"}, Quote: "Catalog: *.example.org."},
						{Kind: "domain", Attrs: map[string]any{"domain": "edge.example.org"}, Quote: "edge.example.org"},
						{Kind: "company", Attrs: map[string]any{"name": "North Lab"}, Quote: "North Lab"},
					}})
				case strings.HasPrefix(prompt, graphStageLinkPrompt):
					var input graphStageLinkInput
					if json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil || len(input.Subjects) != 2 || input.Subjects[1].Name != "edge.example.org" {
						t.Error("only supported identities may be offered")
					}
					links := []graphStageLink{
						{From: "North Lab", To: "edge.example.org", Rel: "operates", Quote: "It also maintains the spare."},
						{From: "s1", To: "s2", Rel: "owns", Quote: "maintains edge.example.org."},
					}
					if tc.wantLinks == 1 {
						links = append(links, graphStageLink{From: "North Lab", To: "edge.example.org", Rel: "maintains", Quote: "North Lab maintains edge.example.org."})
					}
					writeBasicGraphResponse(t, w, req, map[string]any{"links": links})
				default:
					t.Error("unexpected stage")
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			t.Cleanup(endpoint.Close)
			e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
			thread, err := e.CreateThread("Catalog review", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Check records", store.TurnDone)
			event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
			done := runBasicGraph(t, e, thread.ID)
			if done.Status != store.TurnDone || !strings.Contains(done.Final, "Skipped 1 subject") || !strings.Contains(done.Final, "2 relationship") {
				t.Fatalf("expected a completed review with skip counts, got %s %s %s", done.Status, done.Error, done.Final)
			}
			view := readBasicGraph(t, e, thread.ID)
			if len(view.Subjects) != 2 || len(view.Links) != tc.wantLinks {
				t.Fatalf("wrong grounded graph: %+v", view)
			}
			for _, link := range view.Links {
				if link.Rel != "maintains" || len(link.Evidence) != 1 || link.Evidence[0].Seq != event.Seq {
					t.Fatalf("incorrect link or original evidence: %+v", link)
				}
			}
			events, err := e.store.ListTurnEvents(done.ID)
			if err != nil {
				t.Fatal(err)
			}
			var reviews strings.Builder
			for _, ev := range events {
				if ev.Kind == KindGraphEnrichmentReview {
					reviews.WriteString(ev.Text)
				}
			}
			trace := reviews.String()
			if strings.Count(trace, `"verdict":"unsupported"`) != 3 || strings.Count(trace, `"reason":"missing_endpoint_evidence"`) != 2 ||
				!strings.Contains(trace, `"reason":"unsupported_identity"`) || !strings.Contains(trace, `"section":"subjects"`) ||
				!strings.Contains(trace, `"section":"links"`) || strings.Contains(trace, "example.org") || strings.Contains(trace, "North Lab") || strings.Contains(trace, "spare") {
				t.Fatalf("missing or unredacted trace: %s", trace)
			}
			if next := runBasicGraph(t, e, thread.ID); next.Status != store.TurnDone || calls.Load() != 2 || readBasicGraph(t, e, thread.ID).Revision != view.Revision {
				t.Fatalf("a reviewed excerpt was repeated: %s, %d requests", next.Status, calls.Load())
			}
		})
	}
}
