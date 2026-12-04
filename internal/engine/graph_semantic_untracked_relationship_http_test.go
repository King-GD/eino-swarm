package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticUntrackedRelationshipAbstainsWithoutSendingAnEmptyRepair(t *testing.T) {
	const underlying = "The maintenance register changed a prior instruction. Oslo Workshop supplies lamp shades to Birch Studio."
	const factQuote = "Oslo Workshop supplies lamp shades to Birch Studio."
	for _, sibling := range []bool{false, true} {
		t.Run(fmt.Sprintf("supported_sibling=%t", sibling), func(t *testing.T) {
			var reviews atomic.Int32
			e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if step != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 || sources[0].Repair != nil {
					t.Error("the absence of any offered target must not trigger a repair request")
					http.Error(w, "unexpected draft request", http.StatusBadRequest)
					return
				}
				ref := sources[0].Seq
				replacement := companyGraphFixtureProposal(ref, "Unestablished workshop", "Unestablished retailer").Facts[0]
				proposal := graphSemanticProposal{Source: ref, LinkEdits: []graphSemanticLinkEdit{{
					Status: graph.LinkSuperseded, Detail: "An older instruction was withdrawn", Citations: semanticQuote(ref, underlying), Replacement: &replacement,
				}}}
				if sibling {
					fact := companyGraphFixtureProposal(ref, "Oslo Workshop", "Birch Studio").Facts[0]
					fact.Rel, fact.Citations = "supplies", semanticQuote(ref, factQuote)
					proposal.Facts = []graphSemanticFact{fact}
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
			}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
				reviews.Add(1)
				var candidates []graphReviewCandidate
				if !sibling || json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil || len(candidates) != 1 || candidates[0].Operation != "assert" ||
					strings.Contains(req.Messages[1].Content, "Unestablished retailer") {
					t.Error("the independent reviewer should receive only the supported sibling proposal")
					http.Error(w, "unexpected review request", http.StatusBadRequest)
					return
				}
				graphReviewFixtureReply(w, req, []graphReviewDecision{{ID: candidates[0].ID, Verdict: "supported"}})
			})
			thread, err := e.CreateThread("Record maintenance work", "", "")
			if err != nil {
				t.Fatal(err)
			}
			historical := saveGraphReplaySource(t, e, thread.ID, "Record the current entries", store.TurnDone)
			original := replayFixtureEvent(t, e, historical, store.Event{Kind: "done", Text: underlying})
			turn, view := runUntrackedRelationshipFixture(t, e, thread.ID)
			want := 0
			if sibling {
				want = 1
			}
			if turn.Status != store.TurnDone || len(requests.snapshot()) != 1 || int(reviews.Load()) != want || len(view.Links) != want || len(view.Subjects) != 2*want {
				t.Fatalf("deterministic abstention changed the outcome: status=%s error=%s drafts=%d review=%d graph=%+v", turn.Status, turn.Error, len(requests.snapshot()), reviews.Load(), view)
			}
			if sibling && (view.Links[0].Rel != "supplies" || len(view.Links[0].Evidence) != 1 || view.Links[0].Evidence[0].Seq != original.Seq) {
				t.Fatalf("the independent assertion lost its exact origin: %+v", view.Links[0])
			}
			if !hasUntrackedRelationshipFixtureReceipt(t, e, turn.ID) {
				t.Fatal("no durable unsupported relationship receipt was recorded")
			}
		})
	}
}

func TestGraphSemanticUntrackedRelationshipPreservesPreexistingOfferedLinkRecovery(t *testing.T) {
	const change = "Meridian Press stopped delivering ink to Juniper Bindery."
	var known graph.LinkResult
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 ||
			sources[0].Existing == nil || len(sources[0].Existing.Links) != 1 || sources[0].Existing.Links[0].ID != known.ID {
			t.Error("the previously committed relationship should still be offered")
			http.Error(w, "missing stored context", http.StatusBadRequest)
			return
		}
		source := sources[0]
		edit := graphSemanticLinkEdit{Status: graph.LinkSuperseded, Detail: change, Citations: semanticQuote(source.Seq, change)}
		if step == 2 && source.Repair != nil && source.Repair.Section == "link_edits" {
			edit.ID, edit.Version = known.ID, source.Existing.Links[0].Version
		} else if step != 1 || source.Repair != nil {
			t.Error("expected one explicit binding repair against the offered stored link")
			http.Error(w, "unexpected repair", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: source.Seq, LinkEdits: []graphSemanticLinkEdit{edit}}})
	})
	thread, err := e.CreateThread("Update the inventory register", "", "")
	if err != nil {
		t.Fatal(err)
	}
	historical := saveGraphReplaySource(t, e, thread.ID, "Record the latest delivery coverage", store.TurnDone)
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: historical.ID}, graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "from", Kind: "company", Attrs: map[string]any{"name": "Meridian Press"}},
			{Ref: "to", Kind: "company", Attrs: map[string]any{"name": "Juniper Bindery"}},
		},
		Links: []graph.LinkInput{{From: "from", To: "to", Rel: "delivered_ink_to"}},
	})
	if err != nil || len(seed.Links) != 1 {
		t.Fatalf("seed a preexisting link without a literal citation: %+v err=%v", seed, err)
	}
	known = seed.Links[0]
	proof := replayFixtureEvent(t, e, historical, store.Event{Kind: "done", Text: change})
	turn, view := runUntrackedRelationshipFixture(t, e, thread.ID)
	if turn.Status != store.TurnDone || len(requests.snapshot()) != 2 || len(view.Links) != 1 ||
		view.Links[0].ID != known.ID || view.Links[0].Status != graph.LinkSuperseded || len(view.Links[0].History) != 1 ||
		len(view.Links[0].Evidence) != 1 || view.Links[0].Evidence[0].Seq != proof.Seq || hasUntrackedRelationshipFixtureReceipt(t, e, turn.ID) {
		t.Fatalf("repair stopped binding a valid stored target: status=%s error=%s drafts=%d graph=%+v", turn.Status, turn.Error, len(requests.snapshot()), view)
	}
}

func TestGraphSemanticUntrackedRelationshipDoesNotHideExtractionFailure(t *testing.T) {
	const note = "The previous routing entry was withdrawn."
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) == 0 {
			http.Error(w, "invalid request fixture", http.StatusBadRequest)
			return
		}
		switch step {
		case 1:
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"proposals":[`}, "stop")
		case 2:
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: sources[0].Seq, LinkEdits: []graphSemanticLinkEdit{{
				Status: graph.LinkSuperseded, Detail: note, Citations: semanticQuote(sources[0].Seq, note),
			}}}})
		case 3:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTeapot)
			fmt.Fprint(w, `{"error":{"message":"fixture extraction transport failed"}}`)
		case 4:
			if sources[0].Repair == nil {
				t.Error("partial extraction must preserve the existing repair path")
			}
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{})
		default:
			t.Errorf("unexpected extraction/review at step %d", step)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	})
	thread, err := e.CreateThread("Read the routing summaries", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{note, "The new routing summary is ready."} {
		historical := saveGraphReplaySource(t, e, thread.ID, "Read the earlier summary", store.TurnDone)
		replayFixtureEvent(t, e, historical, store.Event{Kind: "done", Text: text})
	}
	turn, view := runUntrackedRelationshipFixture(t, e, thread.ID)
	if turn.Status != store.TurnError || !strings.Contains(turn.Error, "fixture extraction transport failed") || len(requests.snapshot()) != 4 || len(view.Links) != 0 ||
		hasUntrackedRelationshipFixtureReceipt(t, e, turn.ID) {
		t.Fatalf("partial extraction was masked: status=%s err=%s requests=%d graph=%+v", turn.Status, turn.Error, len(requests.snapshot()), view)
	}
}

func runUntrackedRelationshipFixture(t *testing.T, e *Engine, thread string) (*store.Turn, store.GraphView) {
	t.Helper()
	job, err := e.EnrichGraph(thread)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread)
	view, err := e.ReadThreadGraph(t.Context(), thread, store.GraphQuery{All: true, Limit: -1, IncludeHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	return finished, view
}

func hasUntrackedRelationshipFixtureReceipt(t *testing.T, e *Engine, turnID string) bool {
	t.Helper()
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(events, func(event store.Event) bool {
		return event.Kind == KindGraphEnrichmentReview && strings.Contains(event.Text, `"section":"link_edits"`) &&
			strings.Contains(event.Text, `"verdict":"unsupported"`) && strings.Contains(event.Text, `"reason":"untracked_relationship"`)
	})
}

func TestGraphSemanticUntrackedRelationshipDoesNotHideExplicitTargetErrors(t *testing.T) {
	const note = "Dune Books stopped sending order slips to Wren Studio."
	for _, useStoredID := range []bool{false, true} {
		t.Run(fmt.Sprintf("explicit_id=%t", useStoredID), func(t *testing.T) {
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 || step > 2 {
					t.Error("expected one draft and one existing targeted repair")
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				source := sources[0]
				if step == 2 && (source.Repair == nil || source.Repair.Section != "link_edits") {
					t.Error("a supplied target keeps normal validation and repair")
				}
				edit := graphSemanticLinkEdit{Status: graph.LinkSuperseded, Detail: note, Citations: semanticQuote(source.Seq, note)}
				if useStoredID {
					edit.ID, edit.Version = "unoffered-fixture-link", 1
				} else {
					edit.Target = &graphSemanticTarget{Source: source.Seq, Index: 0}
				}
				proposal := graphSemanticProposal{Source: source.Seq, LinkEdits: []graphSemanticLinkEdit{edit}}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{proposal})
			})
			thread, err := e.CreateThread("Read the ordering log", "", "")
			if err != nil {
				t.Fatal(err)
			}
			historical := saveGraphReplaySource(t, e, thread.ID, "Record delivery changes", store.TurnDone)
			replayFixtureEvent(t, e, historical, store.Event{Kind: "done", Text: note})
			turn, view := runUntrackedRelationshipFixture(t, e, thread.ID)
			if turn.Status != store.TurnError || !strings.Contains(turn.Error, "offered id and version or earlier target") ||
				len(requests.snapshot()) != 2 || view.Revision != 0 || hasUntrackedRelationshipFixtureReceipt(t, e, turn.ID) {
				t.Fatalf("a supplied invalid target bypassed failure handling: status=%s err=%s requests=%d graph=%+v", turn.Status, turn.Error, len(requests.snapshot()), view)
			}
		})
	}
}
