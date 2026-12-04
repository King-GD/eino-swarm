package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/eino-contrib/jsonschema"
)

func TestGraphStandaloneSubjectRepairKeepsGoodSiblingsAndExactScope(t *testing.T) {
	const siblingQuote = "Western Pier houses the records."
	const originalQuote = "The printed program calls the main exhibit Harborlight."
	const otherQuote = "The separately documented trial is called Starlane."
	const body = siblingQuote + " " + originalQuote + " " + otherQuote

	for _, tc := range []struct {
		name   string
		change func(*graphSemanticProposal)
	}{
		{name: "repairs one invalid catalog entry"},
		{name: "rejects a structurally invalid repair", change: func(p *graphSemanticProposal) { p.Subjects[0].Attrs["another_unknown_field"] = true }},
		{name: "rejects switching to a different named find", change: func(p *graphSemanticProposal) {
			p.Subjects[0].Attrs["name"] = "Starlane"
			p.Subjects[0].Citations[0].Quote = otherQuote
		}},
		{name: "rejects a forged source handle", change: func(p *graphSemanticProposal) { p.Subjects[0].Citations[0].SourceRef += 1000 }},
		{name: "rejects a different operation", change: func(p *graphSemanticProposal) { p.Subjects[0].ID = "sj_different" }},
		{name: "rejects sibling mutations in a repair", change: func(p *graphSemanticProposal) {
			p.Todos = []graphSemanticTodo{{TodoInput: graph.TodoInput{Title: "Unrequested extra write"}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var wire struct {
					Input  []answerResponsesItem `json:"input"`
					Stream bool                  `json:"stream"`
					Text   struct {
						Format struct {
							Type   string             `json:"type"`
							Schema *jsonschema.Schema `json:"schema"`
						} `json:"format"`
					} `json:"text"`
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil || len(wire.Input) != 2 || wire.Text.Format.Type != "json_schema" || wire.Text.Format.Schema == nil {
					t.Errorf("expected native semantic generation over Responses: %v", err)
					http.Error(w, "invalid request fixture", http.StatusBadRequest)
					return
				}
				var sources []graphSemanticSource
				if len(wire.Input[1].Content) != 1 || json.Unmarshal([]byte(wire.Input[1].Content[0].Text), &sources) != nil || len(sources) != 1 {
					t.Error("expected one offered original round")
					http.Error(w, "invalid round fixture", http.StatusBadRequest)
					return
				}
				source := sources[0]
				newSubject := func(kind, name, quote string) graph.SubjectInput {
					return graph.SubjectInput{Kind: kind, Attrs: map[string]any{"name": name}, Citations: semanticQuote(source.Seq, quote)}
				}
				proposal := graphSemanticProposal{Source: source.Seq}
				switch calls.Add(1) {
				case 1:
					invalid := newSubject("other", "Harborlight exhibit named in the printed program", originalQuote)
					invalid.Attrs["extra_description"] = "not a public catalog attribute"
					proposal.Subjects = []graph.SubjectInput{newSubject("company", "Western Pier", siblingQuote), invalid}
				case 2:
					if source.Repair == nil || source.Repair.Section != "subjects" || source.Repair.Index != 1 || source.Repair.Subject == nil ||
						source.Repair.Subject.Attrs["name"] != "Harborlight exhibit named in the printed program" || source.Repair.Fact != nil || source.Repair.Edit != nil ||
						len(wire.Input[0].Content) != 1 || !strings.Contains(wire.Input[0].Content[0].Text, "Repair only subjects[1]") {
						t.Error("repair did not identify only the original failed standalone slot")
					}
					proposals, _ := wire.Text.Format.Schema.Properties.Get("proposals")
					draft := proposals.Items
					subjects, _ := draft.Properties.Get("subjects")
					if !reflect.DeepEqual(draft.Required, []string{"subjects"}) || subjects == nil || subjects.MinItems == nil || subjects.MaxItems == nil ||
						*subjects.MinItems != 1 || *subjects.MaxItems != 1 || subjects.Items.Ref != "#/$defs/"+graphSemanticSubjectDefinition {
						t.Error("native repair schema must require exactly one new standalone subject")
					}
					for _, section := range []string{"facts", "link_edits", "todos"} {
						if _, ok := draft.Properties.Get(section); ok {
							t.Errorf("native repair schema exposes %q", section)
						}
					}
					proposal.Subjects = []graph.SubjectInput{newSubject("other", "Harborlight", originalQuote)}
					if tc.change != nil {
						tc.change(&proposal)
					}
				default:
					t.Error("the source was redrafted after its one repair")
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				payload, _ := json.Marshal(graphSemanticDrafts{Proposals: []graphSemanticProposal{proposal}})
				writeAnswerResponses(w, wire.Stream, []map[string]any{{"type": "message", "role": "assistant", "id": "repair-fixture", "content": []map[string]any{{"type": "output_text", "text": string(payload)}}}})
			}))
			t.Cleanup(endpoint.Close)
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			const fixture = "standalone-repair-fixture"
			e.cfg.Models.Providers = []config.Provider{{ID: fixture, BaseURL: endpoint.URL, Model: fixture, APIMode: config.APIModeResponses}}
			e.cfg.Models.Default = fixture
			e.pool = provider.New(e.cfg)
			thread, err := e.CreateThread("Review program notes", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Capture the records and the main exhibit", store.TurnDone)
			event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: body})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			wantStatus := store.TurnError
			want := map[string]string{"Western Pier": siblingQuote}
			if tc.change == nil {
				wantStatus = store.TurnDone
				want["Harborlight"] = originalQuote
			}
			if err != nil || finished.Status != wantStatus || len(view.Subjects) != len(want) || len(view.Links)+len(view.Todos) != 0 || calls.Load() != 2 {
				t.Fatalf("standalone repair lost valid siblings or reported a false success: %+v, %v, calls=%d", view, err, calls.Load())
			}
			for _, subject := range view.Subjects {
				quote := want[subject.Name]
				if quote == "" || subject.Status != graph.StatusLead || len(subject.Evidence) != 1 {
					t.Fatalf("unexpected repaired subject: %+v", subject)
				}
				citation := subject.Evidence[0]
				start := strings.Index(body, quote)
				if citation.ThreadID != thread.ID || citation.TurnID != source.ID || citation.Seq != event.Seq || citation.Span == nil || citation.Span.Start != start || citation.Span.End != start+len(quote) {
					t.Fatalf("standalone evidence did not resolve to the real source: %+v", citation)
				}
			}
		})
	}
}

func TestGraphStandaloneAndRelationshipRepairsShareOneSourceBudget(t *testing.T) {
	const factQuote = "Pine Ledger sent its inventory to Iris Workshop."
	const siblingQuote = "The ledger note names Facet."
	const badQuote = "The education fair has an afternoon program."
	var reviews atomic.Int32
	e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
			t.Error("expected one historical source")
			http.Error(w, "invalid source", http.StatusBadRequest)
			return
		}
		source := sources[0]
		proposal := companyGraphFixtureProposal(source.Seq, "Pine Ledger", "Iris Workshop")
		proposal.Facts[0].Rel = "sent_to"
		proposal.Facts[0].Citations = semanticQuote(source.Seq, factQuote)
		switch step {
		case 1:
			proposal.Facts[0].To = proposal.Facts[0].From
			proposal.Subjects = []graph.SubjectInput{
				{Kind: "other", Attrs: map[string]any{"name": "Facet"}, Citations: semanticQuote(source.Seq, siblingQuote)},
				{Kind: "other", Attrs: map[string]any{"name": "the education fair afternoon program"}, Citations: semanticQuote(source.Seq, badQuote)},
			}
		case 2:
			if source.Repair == nil || source.Repair.Section != "facts" || source.Repair.Subject != nil {
				t.Error("relationship validation should spend this source's repair")
			}
		default:
			t.Error("standalone validation spent a second repair for this source")
			http.Error(w, "unexpected repair", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		reviews.Add(1)
		acceptGraphReviewFixture(t, w, req)
	})
	thread, err := e.CreateThread("Check the ledger", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Capture recorded facts", store.TurnDone)
	replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: factQuote + " " + siblingQuote + " " + badQuote})
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnError || len(view.Subjects) != 3 || len(view.Links) != 1 || len(requests.snapshot()) != 2 || reviews.Load() != 1 {
		t.Fatalf("second invalid slot must remain incomplete without losing valid writes: %+v, %v, calls=%d, reviews=%d", view, err, len(requests.snapshot()), reviews.Load())
	}
	for _, subject := range view.Subjects {
		if subject.Name == "Facet" {
			return
		}
	}
	t.Fatal("the valid standalone sibling was lost")
}

func TestGraphStandaloneRepairFillsMissingQuoteOnlyInsideTheOriginalSource(t *testing.T) {
	const subjectQuote = "The signed card identifies Harborlight."
	const otherPassage = "An earlier draft also mentions Harborlight."
	const siblingQuote = "Western Pier houses the archive."
	const receiptBody = subjectQuote + " " + otherPassage

	for _, tc := range []struct {
		name        string
		original    string
		repair      string
		wantSubject bool
	}{
		{name: "fills missing quote from the selected ref", wantSubject: true},
		{name: "can retain a selected passage", original: "passage", repair: "same passage", wantSubject: true},
		{name: "rejects a different offered ref", repair: "different ref"},
		{name: "rejects an unoffered ref in both attempts", original: "forged ref", repair: "forged ref"},
		{name: "rejects a forged original locator", original: "forged passage", repair: "forged passage"},
		{name: "rejects an invented locator on the right ref", repair: "forged passage"},
		{name: "rejects invented text on the right ref", repair: "invented quote"},
		{name: "rejects switching offered windows of the same ref", original: "passage", repair: "different passage"},
		{name: "rejects moving a nonempty quote within the same ref", original: "quote", repair: "different quote"},
		{name: "rejects choosing evidence for an originally uncited slot", original: "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
					t.Error("expected one historical source")
					http.Error(w, "invalid source", http.StatusBadRequest)
					return
				}
				source := sources[0]
				var receipt graphSemanticPassage
				for _, evidence := range source.Evidence {
					if evidence.Kind == "tool_result" && evidence.Text == receiptBody {
						receipt = evidence
						break
					}
				}
				if len(receipt.Choices) != 2 {
					t.Error("expected two offered passages of the paired tool receipt")
					http.Error(w, "invalid evidence", http.StatusBadRequest)
					return
				}
				subject := graph.SubjectInput{Kind: "other", Attrs: map[string]any{"name": "Harborlight"}}
				citation := graph.Citation{SourceRef: receipt.Seq}
				proposal := graphSemanticProposal{Source: source.Seq}
				switch step {
				case 1:
					switch tc.original {
					case "passage":
						citation.Passage = receipt.Choices[0].ID
						// Force a repair even though this locator can supply its quote.
						subject.Attrs["unlisted_attribute"] = "ignored by the repair"
					case "forged passage":
						citation.Passage = "p_not_offered"
					case "forged ref":
						citation.SourceRef += 1000
					case "quote":
						citation.Quote = subjectQuote
						subject.Attrs["unlisted_attribute"] = "ignored by the repair"
					}
					if tc.original != "none" {
						subject.Citations = []graph.Citation{citation}
					}
					proposal.Subjects = []graph.SubjectInput{
						{Kind: "company", Attrs: map[string]any{"name": "Western Pier"}, Citations: semanticQuote(source.Seq, siblingQuote)},
						subject,
					}
				case 2:
					if source.Repair == nil || source.Repair.Section != "subjects" || source.Repair.Index != 1 {
						t.Error("expected a repair limited to the original standalone slot")
					}
					citation.Quote = subjectQuote
					switch tc.repair {
					case "same passage":
						citation.Passage = receipt.Choices[0].ID
					case "different passage":
						citation.Passage, citation.Quote = receipt.Choices[1].ID, otherPassage
					case "different ref":
						citation.SourceRef = source.Seq
					case "forged passage":
						citation.Passage = "p_not_offered"
					case "forged ref":
						citation.SourceRef += 1000
					case "different quote":
						citation.Quote = otherPassage
					case "invented quote":
						citation.Quote = "An uncited card identifies Harborlight."
					}
					subject.Citations = []graph.Citation{citation}
					proposal.Subjects = []graph.SubjectInput{subject}
				default:
					t.Error("the failed standalone slot got more than one repair")
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
			})
			thread, err := e.CreateThread("Review the signed program", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Capture program findings", store.TurnDone)
			receipt := replayFixtureReceipt(t, e, source, `read({"file_path":"signed-card.txt"})`, receiptBody)
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: siblingQuote + " " + subjectQuote})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			wantStatus, wantCount := store.TurnError, 1
			if tc.wantSubject {
				wantStatus, wantCount = store.TurnDone, 2
			}
			if err != nil || finished.Status != wantStatus || len(view.Subjects) != wantCount || len(requests.snapshot()) != 2 {
				t.Fatalf("expected status %s with %d subjects, got %s with %+v, %v", wantStatus, wantCount, finished.Status, view.Subjects, err)
			}
			for _, subject := range view.Subjects {
				if subject.Name == "Western Pier" {
					continue
				}
				if !tc.wantSubject || subject.Name != "Harborlight" || len(subject.Evidence) != 1 {
					t.Fatalf("unexpected subject in repaired source: %+v", subject)
				}
				evidence := subject.Evidence[0]
				if evidence.ThreadID != thread.ID || evidence.TurnID != source.ID || evidence.Seq != receipt.Seq || evidence.Span == nil || evidence.Span.Start != 0 || evidence.Span.End != len(subjectQuote) {
					t.Fatalf("repaired quote was bound outside the original receipt: %+v", evidence)
				}
			}
		})
	}
}
