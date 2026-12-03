package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticQuoteFailuresDistinguishMissingFromRepeatedProof(t *testing.T) {
	source := graphSemanticSource{Seq: 1, turnID: "round", Text: "Opening entry. Report filed. Closing entry. Report filed."}
	for _, tc := range []struct {
		quote string
		cause error
		hint  string
	}{
		{quote: "Report filed.", cause: errGraphSemanticQuoteRepeated, hint: "distinguish the intended occurrence"},
		{quote: "Reported filed.", cause: errGraphSemanticQuoteMissing, hint: "copy the exact text"},
		{quote: "Opening entry. Report filed."},
	} {
		excerpts, err := source.graphReviewExcerpts("owner", semanticQuote(source.Seq, tc.quote))
		if tc.cause == nil {
			if err != nil || len(excerpts) != 1 || excerpts[0].Quote != tc.quote {
				t.Fatalf("lost unique original quote: %+v, %v", excerpts, err)
			}
			continue
		}
		if !errors.Is(err, tc.cause) || !errors.Is(err, graph.ErrInvalid) || !strings.Contains(graphSemanticRefusalHint(err), tc.hint) {
			t.Fatalf("quote refusal lost its cause or repair hint: %v", err)
		}
	}
}

func TestGraphSemanticShortCitationsCompleteOnlyTheExplicitCurrentPrimarySource(t *testing.T) {
	const raw = "Hawthorn Studio acquired Osprey Studio."
	source := graphSemanticSource{turnID: "current", Evidence: []graphSemanticPassage{
		{Seq: 1, turnID: "current", Kind: "tool_result", Text: raw, whole: true},
		{Seq: 2, turnID: "previous", Kind: "tool_result", Text: raw, whole: true},
		{Seq: 3, turnID: "current", Kind: "tool_result", Text: raw},
		{Seq: 4, turnID: "current", Kind: "tool_result", Text: raw, whole: true, Failed: true},
		{Seq: 5, turnID: "current", Kind: "tool_result", Text: strings.Repeat("留", 200), whole: true},
		{Seq: 6, turnID: "current", Kind: "user_message", Text: "\t ", whole: true},
		{Seq: 7, turnID: "current", Kind: "done", Text: raw, whole: true},
		{Seq: -8, turnID: "current", Kind: "user_message", Text: raw, whole: true},
		{Seq: 10, turnID: "current", Kind: "tool_result", Text: `{"ok":false,"status":"failed","message":"Could not read the register"}`, whole: true},
		{Seq: 11, turnID: "current", Kind: "tool_result", Text: "OK", whole: true},
		{Seq: 12, turnID: "current", Kind: "ask_user_answer", Text: raw, whole: true},
	}}
	for _, tc := range []struct {
		name string
		fact graphSemanticFact
		want string
	}{
		{name: "whole primary", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 1}}}, want: raw},
		{name: "another turn", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 2}}}},
		{name: "clipped", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 3}}}},
		{name: "failed", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 4}}}},
		{name: "too long", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 5}}}},
		{name: "blank", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 6}}}},
		{name: "assistant recap", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 7}}}},
		{name: "suffix", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: -8}}}},
		{name: "missing source", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 9}}}},
		{name: "failed body with clear transport", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 10}}}},
		{name: "bare acknowledgment", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 11}}}},
		{name: "original human answer", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 12}}}, want: raw},
		{name: "explicit passage", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 1, Passage: "explicit"}}}},
		{name: "explicit quote", fact: graphSemanticFact{Citations: []graph.Citation{{SourceRef: 1, Quote: "different quote"}}}, want: "different quote"},
		{name: "earlier fact edit", fact: graphSemanticFact{Target: &graphSemanticTarget{Source: 1}, Citations: []graph.Citation{{SourceRef: 1}}}},
		{name: "stored edit", fact: graphSemanticFact{ID: "id", Version: 1, Citations: []graph.Citation{{SourceRef: 1}}}},
		{name: "unsupported", fact: graphSemanticFact{skip: true, Citations: []graph.Citation{{SourceRef: 1}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proposal := graphSemanticProposal{Facts: []graphSemanticFact{tc.fact}, Subjects: []graph.SubjectInput{{Citations: []graph.Citation{{SourceRef: 1}}}}}
			original := tc.fact.Citations[0]
			source.completeShortFactCitations(&proposal)
			want := original
			want.Quote = tc.want
			if got := proposal.Facts[0].Citations[0]; got != want || proposal.Subjects[0].Citations[0].Quote != "" {
				t.Fatalf("short evidence changed another selection or subject: %+v", proposal)
			}
		})
	}
	source.turnID = ""
	proposal := graphSemanticProposal{Facts: []graphSemanticFact{{Citations: []graph.Citation{{SourceRef: 1}}}}}
	source.completeShortFactCitations(&proposal)
	if proposal.Facts[0].Citations[0].Quote != "" {
		t.Fatal("a source without a turn acquired evidence")
	}
}

func TestGraphSemanticReviewerStillDecidesACompletedShortFactCitation(t *testing.T) {
	for _, tc := range []struct {
		name, verdict string
		repair        bool
	}{
		{name: "direct supported", verdict: "supported"},
		{name: "direct unsupported", verdict: "unsupported"},
		{name: "repaired draft still unsupported", verdict: "unsupported", repair: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const original = "Hawthorn Studio acquired Osprey Studio for the summer pilot only."
			draft := func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 || len(sources[0].Evidence) != 1 || sources[0].Evidence[0].Text != original {
					t.Error("expected one draft with the original primary evidence")
					http.Error(w, "unexpected draft", http.StatusBadRequest)
					return
				}
				if step == 2 && sources[0].Repair != nil && !tc.repair {
					graphSemanticFixtureReply(w, req, []graphSemanticProposal{})
					return
				}
				p := companyGraphFixtureProposal(sources[0].Seq, "Hawthorn Studio", "Osprey Studio")
				if tc.repair {
					// A repair of the quote does not make a reversed relation true.
					p.Facts[0].From, p.Facts[0].To = p.Facts[0].To, p.Facts[0].From
				}
				p.Facts[0].Detail = "summer pilot only"
				p.Facts[0].Citations = []graph.Citation{{SourceRef: sources[0].Evidence[0].Seq}}
				if tc.repair && step == 1 {
					p.Facts[0].Citations[0].Quote = "Missing on the original receipt."
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{p})
			}
			var reviews atomic.Int32
			review := func(w http.ResponseWriter, req scheduleCompletionRequest) {
				reviews.Add(1)
				var candidates []graphReviewCandidate
				if json.Unmarshal([]byte(req.Messages[1].Content), &candidates) == nil && len(candidates) == 1 && candidates[0].Assertion != nil {
					evidence := candidates[0].Assertion.Evidence
					if len(evidence) == 1 && evidence[0].Quote == original && evidence[0].Kind == "tool_result" && candidates[0].Assertion.Detail == "summer pilot only" {
						graphReviewFixtureReply(w, req, []graphReviewDecision{{ID: candidates[0].ID, Verdict: tc.verdict}})
						return
					}
				}
				t.Error("expected exact whole primary proof in the existing independent review")
				http.Error(w, "unexpected review", http.StatusBadRequest)
			}
			e, requests := newGraphReplayHTTPReviewEngine(t, draft, review)
			thread, err := e.CreateThread("Record the pilot evidence", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Read the register", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "tool_call", ToolCallID: "register", Text: "read_register({})"})
			result := replayFixtureEvent(t, e, source, store.Event{Kind: "tool_result", ToolCallID: "register", Text: original})
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "Register consulted."})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			wantDrafts := 1
			if tc.repair {
				wantDrafts++
			}
			if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != wantDrafts || reviews.Load() != 1 {
				t.Fatalf("missing-quote repair must still receive one review: %+v, %v", finished, err)
			}
			if tc.verdict == "unsupported" {
				if len(view.Links)+len(view.Subjects) != 0 {
					t.Fatalf("review refusal still wrote the unproved relationship: %+v", view)
				}
				return
			}
			if len(view.Links) != 1 || len(view.Links[0].Evidence) != 1 {
				t.Fatalf("expected one reviewed relation with its original evidence: %+v", view)
			}
			proof := view.Links[0].Evidence[0]
			if proof.Seq != result.Seq || proof.TurnID != source.ID || proof.Span == nil || proof.Span.Start != 0 || proof.Span.End != len(original) {
				t.Fatalf("stored evidence failed exact event and byte verification: %+v", proof)
			}
		})
	}
}
