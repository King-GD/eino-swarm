package engine

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticReviewKeepsSupportedDirectionAndLeavesAnAbstainedReplacementAtomic(t *testing.T) {
	const first = "The draft map was approved by the planning committee, for the pilot only. A review group examined the minutes."
	const later = "The renamed planning committee now approves only the revised map for the pilot. Its approval of the draft map was withdrawn."
	var reviews atomic.Int32
	e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 2 {
			t.Error("expected one generation containing both rounds")
			http.Error(w, "bad generation request", http.StatusBadRequest)
			return
		}
		firstProof, laterProof := semanticQuote(sources[0].Seq, first), semanticQuote(sources[1].Seq, later)
		committee, draftMap := semanticName("planning_committee"), semanticName("draft_map")
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{
			{Source: sources[0].Seq, Facts: []graphSemanticFact{
				{From: draftMap, To: committee, Rel: "approved", Detail: "Pilot only", Citations: firstProof},
				{From: committee, To: draftMap, Rel: "approved", Detail: "Pilot only", Citations: firstProof},
			}},
			{Source: sources[1].Seq, LinkEdits: []graphSemanticLinkEdit{{
				Target: &graphSemanticTarget{Source: sources[0].Seq, Index: 1}, Status: graph.LinkSuperseded,
				Detail: "Approval of the draft was withdrawn", Citations: laterProof,
				Replacement: &graphSemanticFact{From: committee, To: semanticName("revised_map"), Rel: "approved",
					Detail: "Approval for all deployments", Citations: laterProof},
			}}},
		})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		var candidates []graphReviewCandidate
		if reviews.Add(1) != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil || len(candidates) != 3 {
			t.Error("both rounds and the full replacement must reach one review call")
			http.Error(w, "bad review request", http.StatusBadRequest)
			return
		}
		if candidates[0].Assertion == nil || candidates[1].Assertion == nil || candidates[2].Current == nil || candidates[2].Assertion == nil ||
			!strings.Contains(req.Messages[1].Content, "Pilot only") || len(candidates[1].Assertion.Evidence) != 1 ||
			candidates[1].Assertion.Evidence[0].Quote != first || candidates[2].Operation != "replace" ||
			candidates[2].Assertion.Evidence[0].Quote != later {
			t.Error("review did not receive the exact assertion roles, qualifier, and both pieces of replacement evidence")
		}
		graphReviewFixtureReply(w, req, []graphReviewDecision{
			{ID: candidates[0].ID, Verdict: "unsupported"}, {ID: candidates[1].ID, Verdict: "supported"},
			{ID: candidates[2].ID, Verdict: "unsupported"},
		})
	})
	thread, err := e.CreateThread("Track approvals", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{first, later} {
		round := saveGraphReplaySource(t, e, thread.ID, "Track rollout approvals", store.TurnDone)
		replayFixtureEvent(t, e, round, store.Event{Kind: "done", Text: body})
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, IncludeHistory: true})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 || reviews.Load() != 1 ||
		len(view.Links) != 1 || len(view.Subjects) != 2 || view.Revision != 1 || view.Links[0].Status != graph.LinkCurrent || len(view.Links[0].History) != 0 {
		t.Fatalf("verification wrote an unsupported edge or part of the failed replacement: %+v, %+v, %v", finished, view, err)
	}
	from := slices.IndexFunc(view.Subjects, func(s store.GraphSubject) bool { return s.ID == view.Links[0].FromID })
	if from < 0 || view.Subjects[from].Name != "planning_committee" {
		t.Fatalf("verified relation has reversed roles: %+v", view)
	}
	events, err := e.store.ListTurnEvents(job.ID)
	if err != nil || !slices.ContainsFunc(events, func(ev store.Event) bool {
		return ev.Kind == KindGraphEnrichmentReview && strings.Contains(ev.Text, `"verdict":"unsupported"`) && !strings.Contains(ev.Text, "Pilot only")
	}) {
		t.Fatalf("missing review receipt or raw evidence leaked into it: %v", err)
	}
}

func TestGraphSemanticMissingOrMalformedReviewerCannotBecomeSuccess(t *testing.T) {
	for _, mode := range []string{"provider refusal", "truncated", "malformed JSON", "missing verdict", "unknown verdict", "duplicate verdict"} {
		t.Run(mode, func(t *testing.T) {
			var reviews atomic.Int32
			e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
					t.Error("want one source")
					http.Error(w, "unexpected source", http.StatusBadRequest)
					return
				}
				proposal := companyGraphFixtureProposal(sources[0].Seq, "Willow Studio", "Maple Studio")
				proposal.Facts = append(proposal.Facts, companyGraphFixtureProposal(sources[0].Seq, "Juniper Studio", "Cedar Studio").Facts[0])
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
			}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
				reviews.Add(1)
				switch mode {
				case "provider refusal":
					http.Error(w, "unavailable", http.StatusForbidden)
				case "truncated":
					writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"reviews":[`}, "length")
				case "malformed JSON":
					writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"reviews":[`}, "stop")
				case "missing verdict":
					graphReviewFixtureReply(w, req, []graphReviewDecision{{ID: 1, Verdict: "supported"}})
				case "unknown verdict":
					graphReviewFixtureReply(w, req, []graphReviewDecision{{ID: 1, Verdict: "supported"}, {ID: 2, Verdict: "plausible"}})
				case "duplicate verdict":
					graphReviewFixtureReply(w, req, []graphReviewDecision{{ID: 1, Verdict: "supported"}, {ID: 1, Verdict: "unsupported"}})
				}
			})
			thread, err := e.CreateThread("Review published acquisitions", "", "")
			if err != nil {
				t.Fatal(err)
			}
			round := saveGraphReplaySource(t, e, thread.ID, "Record the acquisitions", store.TurnDone)
			replayFixtureEvent(t, e, round, store.Event{Kind: "done", Text: "Willow Studio acquired Maple Studio. Juniper Studio acquired Cedar Studio."})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			if err != nil || finished.Status != store.TurnError || view.Revision != 0 || len(requests.snapshot()) != 1 || reviews.Load() != 1 {
				t.Fatalf("incomplete review was hidden or a candidate reached the graph: %+v, %+v, %v", finished, view, err)
			}
			events, err := e.store.ListTurnEvents(job.ID)
			if err != nil || !slices.ContainsFunc(events, func(ev store.Event) bool {
				return ev.Kind == KindGraphEnrichmentReview && strings.Contains(ev.Text, `"status":"failed"`)
			}) {
				t.Fatalf("failed review receipt is missing: %v", err)
			}
		})
	}
}

func TestGraphSemanticReviewUsesOnlyTheSelectedOccurrence(t *testing.T) {
	const quote = "The committee approved the pilot map."
	const final = "Draft log: " + quote + " Final log: " + quote
	var reviews atomic.Int32
	e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 || len(sources[0].Choices) != 2 {
			t.Error("the actual model input must offer both occurrences")
			http.Error(w, "missing passage choices", http.StatusBadRequest)
			return
		}
		source := sources[0]
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: source.Seq, Facts: []graphSemanticFact{{
			From: semanticName("committee"), To: semanticName("pilot_map"), Rel: "approved",
			Citations: []graph.Citation{{SourceRef: source.Seq, Quote: quote, Passage: source.Choices[1].ID}},
		}}}})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		reviews.Add(1)
		var candidates []graphReviewCandidate
		if json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil || len(candidates) != 1 || candidates[0].Assertion == nil ||
			len(candidates[0].Assertion.Evidence) != 1 || candidates[0].Assertion.Evidence[0].Quote != quote ||
			candidates[0].Assertion.Evidence[0].Context != "Final log: "+quote || strings.Contains(req.Messages[1].Content, "Draft log") {
			t.Error("the relationship reviewer must see only the original selected occurrence and its nearby context")
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "<think>Review complete.</think>\n```JSON\n" +
			`{"result":{"reviews":[{"id":1,"verdict":"supported"}]}}` + "\n```"}, "stop")
	})
	thread, err := e.CreateThread("Record the final approval", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Record the approval from the final log", store.TurnDone)
	ev := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: final})
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 || reviews.Load() != 1 ||
		len(view.Links) != 1 || len(view.Links[0].Evidence) != 1 || view.Links[0].Evidence[0].Seq != ev.Seq ||
		view.Links[0].Evidence[0].Span == nil || view.Links[0].Evidence[0].Span.Start != strings.LastIndex(final, quote) {
		t.Fatalf("review lost the exact selected occurrence: %+v, %+v, %v", finished, view, err)
	}
}

func TestGraphSemanticDraftRepairIsLimitedToTheFailedRelationshipSlot(t *testing.T) {
	const firstQuote = "Willow Studio supplied Oak Workshop."
	const secondQuote = "Maple Press supplied Elm Studio."
	const todoQuote = "The follow-up review remains open."
	for _, repaired := range []bool{true, false} {
		name := "unrepaired leaves its sibling"
		if repaired {
			name = "legacy repair cannot replace its siblings"
		}
		t.Run(name, func(t *testing.T) {
			var reviews atomic.Int32
			e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
					t.Error("expected one historical source")
					http.Error(w, "invalid source", http.StatusBadRequest)
					return
				}
				source := sources[0]
				fact := func(from, to, quote string) graphSemanticFact {
					item := companyGraphFixtureProposal(source.Seq, from, to).Facts[0]
					item.Rel = "supplied_to"
					item.Citations = semanticQuote(source.Seq, quote)
					return item
				}
				proposal := graphSemanticProposal{Source: source.Seq, Facts: []graphSemanticFact{
					fact("Willow Studio", "Oak Workshop", firstQuote), fact("Maple Press", "Maple Press", secondQuote),
				}, Todos: []graphSemanticTodo{{TodoInput: graph.TodoInput{Title: "Follow-up review", Citations: semanticQuote(source.Seq, todoQuote)}}}}
				if !repaired {
					proposal.Facts = append(proposal.Facts, fact("Extra Invalid", "Extra Invalid", firstQuote))
				}
				if step == 2 {
					if source.Repair == nil || source.Repair.Section != "facts" || source.Repair.Index != 1 || source.Repair.Fact == nil ||
						source.Repair.Fact.To.Attrs["name"] != "Maple Press" || !strings.Contains(req.Messages[0].Content, "Repair only facts[1]") {
						t.Error("repair must identify only the second failed fact")
					}
					// A provider can repeat the old whole proposal. Only its failed
					// indexed relation may affect the result.
					proposal.Facts[0] = fact("Unaffected Draft", "Must Be Ignored", firstQuote)
					proposal.Todos[0].Title = "Unrequested replacement action"
					if repaired {
						proposal.Facts[1] = fact("Maple Press", "Elm Studio", secondQuote)
					} else {
						proposal.Facts[2] = fact("Extraneous Repair", "Must Be Ignored", firstQuote)
					}
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
			}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
				reviews.Add(1)
				payload := req.Messages[1].Content
				if !strings.Contains(payload, `"name":"Oak Workshop"`) || strings.Contains(payload, `"name":"Must Be Ignored"`) || strings.Contains(payload, "Unrequested replacement action") ||
					strings.Contains(payload, `"name":"Elm Studio"`) != repaired {
					t.Errorf("unexpected relationship review payload: %q", payload)
				}
				acceptGraphReviewFixture(t, w, req)
			})
			thread, err := e.CreateThread("Check delivery findings", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Record the deliveries", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: firstQuote + " " + secondQuote + " " + todoQuote})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			wantStatus, wantLinks := store.TurnError, 1
			if repaired {
				wantStatus, wantLinks = store.TurnDone, 2
			}
			if err != nil || finished.Status != wantStatus || len(view.Links) != wantLinks || len(view.Todos) != 1 ||
				view.Todos[0].Title != "Follow-up review" || len(requests.snapshot()) != 2 || reviews.Load() != 1 {
				t.Fatalf("source-local repair overwrote or lost a valid sibling: %+v, %+v, %v", finished, view, err)
			}
		})
	}
}
