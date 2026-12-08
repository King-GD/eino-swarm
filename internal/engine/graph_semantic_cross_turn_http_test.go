package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestBasicGraphLinksALaterAliasToTheOriginalSubject(t *testing.T) {
	const (
		first       = "Event Intake routes work to Delivery Queue (called DQ)."
		next        = "DQ forwards work to Audit Sink."
		verify      = "Audit Sink verified that DQ forwards work to Audit Sink."
		independent = "Ledger Archive is listed separately."
	)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request scheduleCompletionRequest
		if !decodeBasicGraphRequest(t, w, r, &request) {
			return
		}
		switch prompt := request.Messages[0].Content; {
		case strings.HasPrefix(prompt, graphStageSubjectPrompt):
			var subjects []graphStageSubject
			switch request.Messages[1].Content {
			case first:
				subjects = []graphStageSubject{crossTurnCompany("Event Intake"), crossTurnCompany("Delivery Queue")}
			case next:
				subjects = []graphStageSubject{crossTurnCompany("DQ"), crossTurnCompany("Audit Sink")}
			case verify:
				// Each subject citation must refer to its unique occurrence.
				sink := crossTurnCompany("Audit Sink")
				sink.Quote = "DQ forwards work to Audit Sink."
				subjects = []graphStageSubject{crossTurnCompany("DQ"), sink}
			case independent:
				subjects = []graphStageSubject{crossTurnCompany("Ledger Archive")}
			default:
				t.Error("unexpected subject source")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeBasicGraphResponse(t, w, request, map[string]any{"subjects": subjects})
		case strings.HasPrefix(prompt, graphStageLinkPrompt):
			var input graphStageLinkInput
			if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil {
				t.Errorf("decode the offered relationship endpoints: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			handles := make(map[string]string, len(input.Subjects))
			for _, candidate := range input.Subjects {
				handles[candidate.Name] = candidate.Handle
				if (input.Text == next || input.Text == verify) && candidate.Name == "Delivery Queue" &&
					!slices.ContainsFunc(candidate.Aliases, func(alias string) bool { return strings.EqualFold(alias, "DQ") }) {
					t.Errorf("the model cannot connect the current quote to the canonical subject without its alias: %+v", candidate)
				}
			}
			links := []graphStageLink{}
			switch input.Text {
			case first:
				links = append(links, graphStageLink{
					From: handles["Event Intake"], To: handles["Delivery Queue"], Rel: "routes_to", Quote: first,
				})
			case next, verify:
				from := handles["Delivery Queue"]
				if from == "" {
					// Exercise the old successful write of the wrong endpoint.
					from = handles["DQ"]
				}
				links = append(links, graphStageLink{
					From: from, To: handles["Audit Sink"], Rel: "forwards_to", Quote: input.Text,
				})
			case independent:
			default:
				t.Error("unexpected relationship source")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeBasicGraphResponse(t, w, request, map[string]any{"links": links})
		default:
			t.Error("unexpected graph request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	thread, err := e.CreateThread("Follow the delivery pipeline", "", "")
	if err != nil {
		t.Fatal(err)
	}
	enrich := func(text string) (store.Event, store.GraphView) {
		t.Helper()
		turn := saveGraphReplaySource(t, e, thread.ID, "Record the observation", store.TurnDone)
		event := replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: text})
		if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone {
			t.Fatalf("enrichment failed for %q: %+v", text, done)
		}
		return event, readBasicGraph(t, e, thread.ID)
	}
	_, view := enrich(first)
	if len(view.Subjects) != 2 || len(view.Links) != 1 {
		t.Fatalf("the initial graph needs two subjects and one relationship: %+v", view)
	}
	queue := view.Links[0].ToID
	second, view := enrich(next)
	if len(view.Subjects) != 3 || len(view.Links) != 2 {
		var names []string
		for _, node := range view.Subjects {
			names = append(names, node.Name)
		}
		t.Fatalf("the follow-up split the same subject: nodes=%v links=%d", names, len(view.Links))
	}
	linkIndex := slices.IndexFunc(view.Links, func(link store.GraphLink) bool { return link.Rel == "forwards_to" })
	if linkIndex < 0 {
		t.Fatal("the follow-up relationship is missing")
	}
	link := view.Links[linkIndex]
	sink := slices.IndexFunc(view.Subjects, func(node store.GraphSubject) bool { return node.Name == "Audit Sink" })
	if sink < 0 || link.FromID != queue || link.ToID != view.Subjects[sink].ID ||
		len(link.Evidence) != 1 || link.Evidence[0].Seq != second.Seq || link.Evidence[0].Span == nil {
		t.Fatalf("the new relationship must use the original node and the current source: %+v", link)
	}
	third, view := enrich(verify)
	index := slices.IndexFunc(view.Links, func(candidate store.GraphLink) bool { return candidate.ID == link.ID })
	if len(view.Subjects) != 3 || len(view.Links) != 2 || index < 0 ||
		len(view.Links[index].Evidence) != 2 {
		t.Fatalf("another source should add evidence to the same relationship: %+v", view)
	}
	for _, event := range []store.Event{second, third} {
		if !slices.ContainsFunc(view.Links[index].Evidence, func(evidence graph.Evidence) bool {
			return evidence.TurnID == event.TurnID && evidence.Seq == event.Seq && evidence.Span != nil
		}) {
			t.Fatalf("the same relationship dropped the original citation for source %d: %+v", event.Seq, view.Links[index])
		}
	}
	_, view = enrich(independent)
	ledger := slices.IndexFunc(view.Subjects, func(node store.GraphSubject) bool { return node.Name == "Ledger Archive" })
	if len(view.Subjects) != 4 || len(view.Links) != 2 || ledger < 0 ||
		slices.ContainsFunc(view.Links, func(link store.GraphLink) bool {
			id := view.Subjects[ledger].ID
			return link.FromID == id || link.ToID == id
		}) {
		t.Fatalf("an unrelated observation should stay independent: %+v", view)
	}
}

func TestBasicGraphDoesNotGuessWhichSubjectAnAliasNames(t *testing.T) {
	const (
		north     = "North Terminal (called DQ) is listed."
		south     = "South Terminal (called DQ) is listed."
		warehouse = "Supply Warehouse is listed."
		exact     = "DQ is a separately listed organization."
		next      = "DQ forwards work to Audit Sink."
		redefined = "South Terminal (called DQ) forwards work to Audit Sink."
	)
	for _, tc := range []struct {
		name          string
		prior         [2]string
		followup      string
		wantUnlinked  []string
		wantExactLink bool
	}{
		{
			name: "two declarations contest the alias", prior: [2]string{north, south}, followup: next,
			wantUnlinked: []string{"North Terminal", "South Terminal", "Audit Sink"},
		},
		{
			name: "existing exact identity takes precedence", prior: [2]string{exact, north}, followup: next,
			wantExactLink: true,
		},
		{
			name: "a new explicit declaration blocks the old alias", prior: [2]string{north, warehouse}, followup: redefined,
			wantUnlinked: []string{"North Terminal", "Supply Warehouse", "Audit Sink"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subjects := map[string][]graphStageSubject{
				north:     {crossTurnCompany("North Terminal")},
				south:     {crossTurnCompany("South Terminal")},
				warehouse: {crossTurnCompany("Supply Warehouse")},
				exact:     {crossTurnCompany("DQ")},
				// An extractor can omit the newly declared canonical name.
				tc.followup: {crossTurnCompany("DQ"), crossTurnCompany("Audit Sink")},
			}
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request scheduleCompletionRequest
				if !decodeBasicGraphRequest(t, w, r, &request) {
					return
				}
				switch prompt := request.Messages[0].Content; {
				case strings.HasPrefix(prompt, graphStageSubjectPrompt):
					writeBasicGraphResponse(t, w, request, map[string]any{"subjects": subjects[request.Messages[1].Content]})
				case strings.HasPrefix(prompt, graphStageLinkPrompt):
					var input graphStageLinkInput
					if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil {
						t.Errorf("decode the offered relationship endpoints: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					links := []graphStageLink{}
					if input.Text == tc.followup {
						handles := make(map[string]string, len(input.Subjects))
						for _, candidate := range input.Subjects {
							handles[candidate.Name] = candidate.Handle
						}
						if handles["North Terminal"] != "" || handles["South Terminal"] != "" {
							t.Errorf("a contested or separately assigned name authorized a prior alias target: %+v", input.Subjects)
						}
						if tc.wantExactLink {
							links = append(links, graphStageLink{
								From: handles["DQ"], To: handles["Audit Sink"], Rel: "forwards_to", Quote: tc.followup,
							})
						}
					}
					writeBasicGraphResponse(t, w, request, map[string]any{"links": links})
				default:
					t.Error("unexpected graph request")
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			t.Cleanup(endpoint.Close)
			e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
			thread, err := e.CreateThread("Keep distinct identities", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var exactID string
			for _, text := range append(tc.prior[:], tc.followup) {
				turn := saveGraphReplaySource(t, e, thread.ID, "Record the observation", store.TurnDone)
				replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: text})
				if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone {
					t.Fatalf("enrichment failed for %q: %+v", text, done)
				}
				if text == exact {
					view := readBasicGraph(t, e, thread.ID)
					if len(view.Subjects) != 1 || view.Subjects[0].Name != "DQ" {
						t.Fatalf("the exact identity was not recorded: %+v", view)
					}
					exactID = view.Subjects[0].ID
				}
			}
			view := readBasicGraph(t, e, thread.ID)
			if tc.wantExactLink {
				if len(view.Subjects) != 3 || len(view.Links) != 1 || view.Links[0].FromID != exactID {
					t.Fatalf("the follow-up must connect to the exact existing node: %+v", view)
				}
				return
			}
			if len(view.Links) != 0 {
				t.Fatalf("the follow-up must not choose an ambiguous endpoint: %+v", view.Links)
			}
			for _, name := range tc.wantUnlinked {
				if !slices.ContainsFunc(view.Subjects, func(node store.GraphSubject) bool { return node.Name == name }) {
					t.Fatalf("the follow-up dropped a distinct subject %q: %+v", name, view.Subjects)
				}
			}
		})
	}
}

func TestBasicGraphKeepsIdentityAndRelationshipEvidenceWhenContinuingAnAlias(t *testing.T) {
	const (
		firstRegistered = "North Terminal (called DQ) has registration A-1."
		nextRegistered  = "DQ with registration B-2 forwards work to Audit Sink."
		firstChain      = "Delivery Queue (called DQ) is listed."
		nextChain       = "DQ (called Work Queue) is registered. Work Queue forwards work to Audit Sink."
		chainQuote      = "Work Queue forwards work to Audit Sink."
	)
	for _, tc := range []struct {
		name                string
		first, next, quote  string
		original, followup  graphStageSubject
		wantFrom, wantAlias string
		wantSubjects        int
	}{
		{
			name:  "a different registration is a different subject",
			first: firstRegistered, next: nextRegistered, quote: nextRegistered,
			original: graphStageSubject{Kind: "company", Attrs: map[string]any{"name": "North Terminal", "reg_no": "A-1"}, Quote: firstRegistered},
			followup: graphStageSubject{Kind: "company", Attrs: map[string]any{"name": "DQ", "reg_no": "B-2"}, Quote: nextRegistered},
			wantFrom: "DQ", wantSubjects: 3,
		},
		{
			name:  "an old spelling introduces a new spelling",
			first: firstChain, next: nextChain, quote: chainQuote,
			original: crossTurnCompany("Delivery Queue"),
			followup: crossTurnCompany("DQ"),
			wantFrom: "Delivery Queue", wantAlias: "Work Queue", wantSubjects: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request scheduleCompletionRequest
				if !decodeBasicGraphRequest(t, w, r, &request) {
					return
				}
				switch prompt := request.Messages[0].Content; {
				case strings.HasPrefix(prompt, graphStageSubjectPrompt):
					subjects := []graphStageSubject{tc.original}
					if request.Messages[1].Content == tc.next {
						subjects = []graphStageSubject{tc.followup, crossTurnCompany("Audit Sink")}
					}
					writeBasicGraphResponse(t, w, request, map[string]any{"subjects": subjects})
				case strings.HasPrefix(prompt, graphStageLinkPrompt):
					var input graphStageLinkInput
					if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil {
						t.Errorf("decode the offered relationship endpoints: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					handles := make(map[string]string, len(input.Subjects))
					for _, candidate := range input.Subjects {
						handles[candidate.Name] = candidate.Handle
						if tc.wantAlias != "" && candidate.Name == tc.wantFrom &&
							!slices.ContainsFunc(candidate.Aliases, func(alias string) bool { return strings.EqualFold(alias, tc.wantAlias) }) {
							t.Errorf("the canonical endpoint must offer the newly declared spelling %q: %+v", tc.wantAlias, candidate)
						}
					}
					from := handles[tc.wantFrom]
					if from == "" {
						// Let the old implementation write its wrong endpoint so the
						// final stored graph also exposes that failure.
						from = handles["North Terminal"]
					}
					writeBasicGraphResponse(t, w, request, map[string]any{"links": []graphStageLink{
						{From: from, To: handles["Audit Sink"], Rel: "forwards_to", Quote: tc.quote},
					}})
				default:
					t.Error("unexpected graph request")
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			t.Cleanup(endpoint.Close)
			e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
			thread, err := e.CreateThread("Keep alias evidence attached to the right identity", "", "")
			if err != nil {
				t.Fatal(err)
			}
			enrich := func(text string) (store.Event, store.GraphView) {
				t.Helper()
				turn := saveGraphReplaySource(t, e, thread.ID, "Record the observation", store.TurnDone)
				event := replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: text})
				if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone {
					t.Fatalf("enrichment failed for %q: %+v", text, done)
				}
				return event, readBasicGraph(t, e, thread.ID)
			}
			_, initial := enrich(tc.first)
			if len(initial.Subjects) != 1 || len(initial.Links) != 0 {
				t.Fatalf("expected a single prior subject: %+v", initial)
			}
			event, view := enrich(tc.next)
			nodes := make(map[string]store.GraphSubject, len(view.Subjects))
			for _, node := range view.Subjects {
				nodes[node.Name] = node
			}
			from, to := nodes[tc.wantFrom], nodes["Audit Sink"]
			if len(view.Subjects) != tc.wantSubjects || from.ID == "" || to.ID == "" || len(view.Links) != 1 {
				t.Fatalf("unexpected subjects or links after the follow-up: %+v", view)
			}
			if tc.wantAlias != "" && from.ID != initial.Subjects[0].ID {
				t.Fatalf("the new spelling must reuse the original subject: before=%+v after=%+v", initial.Subjects[0], from)
			}
			if tc.wantAlias == "" {
				prior := nodes["North Terminal"]
				if from.ID == prior.ID || from.Attrs["reg_no"] != "B-2" || prior.ID != initial.Subjects[0].ID || prior.Attrs["reg_no"] != "A-1" {
					t.Fatalf("distinct registrations were merged or lost: earlier=%+v later=%+v", prior, from)
				}
			}
			link := view.Links[0]
			if link.FromID != from.ID || link.ToID != to.ID || len(link.Evidence) != 1 {
				t.Fatalf("the relationship did not use the expected subject IDs: %+v", link)
			}
			citation := link.Evidence[0]
			start := strings.Index(tc.next, tc.quote)
			if citation.Seq != event.Seq || citation.TurnID != event.TurnID || citation.Span == nil ||
				citation.Span.Start != start || citation.Span.End != start+len(tc.quote) {
				t.Fatalf("the relationship did not retain the exact current quote: %+v", citation)
			}
		})
	}
}

func crossTurnCompany(name string) graphStageSubject {
	return graphStageSubject{Kind: "company", Attrs: map[string]any{"name": name}, Quote: name}
}
