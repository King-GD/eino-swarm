package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticPrimaryReviewWritesOnlyTheSelectedExactOriginalEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{name: "direct_primary", want: "done"},
		{name: "full_primary", want: "done"},
		{name: "inverse_direction", want: "abstain"},
		{name: "different_qualification", want: "abstain"},
		{name: "citation_bound_identity", want: "abstain"},
		{name: "foreign_proof", want: "error"},
		{name: "duplicate_proof", want: "error"},
		{name: "null_proof", want: "error"},
		{name: "proof_on_unsupported", want: "error"},
		{name: "rewrite_claim", want: "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primaryText := "Register header.\nClover Company acquired River Company for the May pilot.\nUpdated by the registrar."
			primaryQuote := "Clover Company acquired River Company for the May pilot."
			wantQuote := primaryQuote
			if tc.name == "full_primary" {
				primaryQuote = "Clover Company acquired River Company."
				primaryText = "Register header.\n" + primaryQuote + " The acquisition applies only to the May pilot."
				wantQuote = primaryText
			}
			if tc.name == "citation_bound_identity" {
				primaryText = "The registrar records that clover company acquired River Company for the May pilot."
			}
			const otherText = "Pine Company acquired Hazel Company for the May pilot."
			const recap = "The June summary covers Clover Company and River Company, and Pine Company and Hazel Company."
			var drafts, reviews atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Input []answerResponsesItem `json:"input"`
					Text  json.RawMessage       `json:"text"`
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Input) != 2 ||
					len(request.Input[0].Content) != 1 || len(request.Input[1].Content) != 1 {
					t.Error("expected one graph source or review packet")
					http.Error(w, "invalid packet", http.StatusBadRequest)
					return
				}
				system, input := request.Input[0].Content[0].Text, request.Input[1].Content[0].Text
				if !strings.HasPrefix(system, graphSemanticReviewPrompt) {
					drafts.Add(1)
					var sources []graphSemanticSource
					if json.Unmarshal([]byte(input), &sources) != nil || len(sources) != 1 {
						t.Error("expected one historical round")
						http.Error(w, "invalid draft source", http.StatusBadRequest)
						return
					}
					left, right := "Clover Company", "River Company"
					if tc.name == "inverse_direction" {
						left, right = right, left
					}
					first := companyGraphFixtureProposal(sources[0].Seq, left, right).Facts[0]
					second := companyGraphFixtureProposal(sources[0].Seq, "Pine Company", "Hazel Company").Facts[0]
					first.Citations, second.Citations = semanticQuote(sources[0].Seq, recap), semanticQuote(sources[0].Seq, recap)
					if tc.name == "citation_bound_identity" {
						first.From.Kind = "other"
					}
					first.Detail = "May pilot only"
					if tc.name == "different_qualification" {
						first.Detail = "All customers permanently"
					}
					args, _ := json.Marshal(graphSemanticDrafts{Proposals: []graphSemanticProposal{{Source: sources[0].Seq, Facts: []graphSemanticFact{first, second}}}})
					writeAnswerResponses(w, false, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": string(args)}}}})
					return
				}
				reviews.Add(1)
				var items []graphReviewCandidate
				const reviewFormat = `"name":"work_graph_reviews"`
				if json.Unmarshal([]byte(input), &items) != nil || len(items) != 2 || !strings.Contains(system, graphSemanticPrimaryReviewPrompt) ||
					!strings.Contains(string(request.Text), reviewFormat) || !strings.Contains(string(request.Text), `"proof"`) {
					t.Error("same native review must receive proof offers and their selector schema")
					http.Error(w, "invalid review", http.StatusBadRequest)
					return
				}
				proofs := items[0].PrimaryProof
				if tc.name == "citation_bound_identity" {
					if len(proofs) != 0 || len(items[1].PrimaryProof) == 0 {
						t.Error("a different literal spelling must not change the reviewed entity")
						http.Error(w, "unbound proof offered", http.StatusBadRequest)
						return
					}
					out := `{"reviews":[{"id":1,"verdict":"unsupported"},{"id":2,"verdict":"unsupported"}]}`
					writeAnswerResponses(w, false, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": out}}}})
					return
				}
				short := slices.IndexFunc(proofs, func(proof graphReviewPrimaryOffer) bool {
					return proof.Quote == primaryQuote && proof.Kind == "tool_result"
				})
				full := slices.IndexFunc(proofs, func(proof graphReviewPrimaryOffer) bool {
					return proof.Quote == primaryText && proof.Kind == "tool_result"
				})
				if len(proofs) != 2 || short < 0 || full < 0 || len(items[1].PrimaryProof) != 1 ||
					items[1].PrimaryProof[0].Quote != otherText || items[1].PrimaryProof[0].Kind != "user_message" ||
					proofs[short].ID == items[1].PrimaryProof[0].ID || items[0].Assertion.Evidence[0].Quote != recap {
					t.Errorf("expected only the original direct receipts scoped independently: %s", input)
					http.Error(w, "invalid proof offers", http.StatusBadRequest)
					return
				}
				id := proofs[short].ID
				if tc.name == "full_primary" {
					id = proofs[full].ID
				}
				first := fmt.Sprintf(`{"id":1,"verdict":"supported","proof":[%d]}`, id)
				switch tc.name {
				case "inverse_direction", "different_qualification":
					first = `{"id":1,"verdict":"unsupported"}`
				case "foreign_proof":
					first = fmt.Sprintf(`{"id":1,"verdict":"supported","proof":[%d]}`, items[1].PrimaryProof[0].ID)
				case "duplicate_proof":
					first = fmt.Sprintf(`{"id":1,"verdict":"supported","proof":[%d,%d]}`, id, id)
				case "null_proof":
					first = `{"id":1,"verdict":"supported","proof":null}`
				case "proof_on_unsupported":
					first = fmt.Sprintf(`{"id":1,"verdict":"unsupported","proof":[%d]}`, id)
				case "rewrite_claim":
					first = fmt.Sprintf(`{"id":1,"verdict":"supported","proof":[%d],"rel":"reported"}`, id)
				}
				out := `{"reviews":[` + first + `,{"id":2,"verdict":"unsupported"}]}`
				writeAnswerResponses(w, false, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": out}}}})
			}))
			t.Cleanup(endpoint.Close)
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
			e.cfg.Models.Providers = []config.Provider{{ID: "primary-proof", BaseURL: endpoint.URL, Model: "fixture", APIMode: config.APIModeResponses}}
			e.pool = provider.New(e.cfg)
			thread, err := e.CreateThread("Record register statements", "primary-proof", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Record the transaction", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "user_message", Text: otherText})
			replayFixtureEvent(t, e, source, store.Event{Kind: "tool_call", ToolCallID: "valid", Text: `read_register({})`})
			original := replayFixtureEvent(t, e, source, store.Event{Kind: "tool_result", ToolCallID: "valid", Text: primaryText})
			replayFixtureEvent(t, e, source, store.Event{Kind: "tool_result", ToolCallID: "unpaired", Text: "Clover Company acquired River Company in another country."})
			replayFixtureEvent(t, e, source, store.Event{Kind: "tool_call", ToolCallID: "failed", Text: `read_register({})`})
			replayFixtureEvent(t, e, source, store.Event{Kind: "tool_result", ToolCallID: "failed", Text: `{"success":false,"report":"Clover Company acquired River Company."}`})
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: recap})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			if err != nil || drafts.Load() != 1 || reviews.Load() != 1 {
				t.Fatalf("one draft and one review required: drafts=%d reviews=%d err=%v", drafts.Load(), reviews.Load(), err)
			}
			if tc.want != "done" {
				wantStatus := store.TurnError
				if tc.want == "abstain" {
					wantStatus = store.TurnDone
				}
				if finished.Status != wantStatus || view.Revision != 0 {
					t.Fatalf("rejected proof must not write: status=%s error=%s revision=%d", finished.Status, finished.Error, view.Revision)
				}
				return
			}
			if finished.Status != store.TurnDone || len(view.Links) != 1 || len(view.Links[0].Evidence) != 1 {
				t.Fatalf("expected a single reviewed relationship: turn=%+v links=%+v", finished, view.Links)
			}
			link := view.Links[0]
			evidence := link.Evidence[0]
			offset := strings.Index(primaryText, wantQuote)
			if link.Rel != "acquired" || link.Attrs["detail"] != "May pilot only" || evidence.Seq != original.Seq || evidence.TurnID != source.ID ||
				evidence.Span == nil || evidence.Span.Start != offset || evidence.Span.End != offset+len(wantQuote) {
				t.Fatalf("citation drifted or rewrote the fixed assertion: link=%+v evidence=%+v", link, evidence)
			}
		})
	}
}

func TestGraphSemanticPrimaryProofSkipsKnownPlaceholdersAndLimitsTheReviewPacket(t *testing.T) {
	for _, text := range []string{`"ok"`, `"pending"`, `{"status":"pending"}`, `{"ok":false}`, swarm.HandoffUnknownToolResult,
		swarm.InterruptedToolResult, resumeToolStopped, microcompactPlaceholder, "context canceled"} {
		if graphReviewUsableToolProof(text) {
			t.Errorf("published a result placeholder as proof: %q", text)
		}
	}
	if !graphReviewUsableToolProof("The document records the April inventory count.") {
		t.Fatal("valid full tool result was refused")
	}
	oneRole := graphReviewPrimaryOffer{roles: 1}
	bothRoles := graphReviewPrimaryOffer{roles: 3}
	otherRole := graphReviewPrimaryOffer{roles: 2}
	selected := graphReviewRankPrimary([]graphReviewPrimaryOffer{oneRole, oneRole, oneRole, oneRole, otherRole})
	if len(selected) != graphReviewPrimaryChoices || selected[0].roles != 1 || selected[len(selected)-1].roles != 2 {
		t.Fatalf("dropped all evidence for a complementary endpoint: %+v", selected)
	}
	selected = graphReviewRankPrimary([]graphReviewPrimaryOffer{oneRole, oneRole, oneRole, bothRoles})
	if len(selected) != graphReviewPrimaryChoices || selected[0].roles != 3 {
		t.Fatalf("a passage covering both endpoints should be offered first: %+v", selected)
	}
	kind := graph.MustDefault().Kind("company")
	entity := graphSemanticEntity{Kind: kind.ID, Attrs: map[string]any{"name": "枫叶公司"}}
	if graphReviewMatchedRoles("据资料，枫叶公司承担了项目。", [2][]string{graphReviewIdentityTerms(entity), nil}) != 1 {
		t.Fatal("phrase ranking did not recognize the current non-Latin identity")
	}
	var base, withOffers []graphReviewCandidate
	for i := 0; i < 32; i++ {
		candidate := graphReviewCandidate{ID: i + 1, Operation: "assert"}
		base = append(base, candidate)
		candidate.PrimaryProof = slices.Repeat([]graphReviewPrimaryOffer{{
			graphReviewExcerpt: graphReviewExcerpt{Kind: "tool_result", Quote: strings.Repeat("&", 110)},
		}}, graphReviewPrimaryChoices)
		withOffers = append(withOffers, candidate)
	}
	original, _ := json.Marshal(base)
	packet, added, err := graphReviewPackPrimary(withOffers)
	if err != nil || !added || len(packet) <= len(original) || len(packet)-len(original) > graphReviewPrimaryBytes || len(packet) > graphReviewMaxBytes {
		t.Fatalf("packet exceeded the encoded budget: original=%d final=%d added=%v err=%v", len(original), len(packet), added, err)
	}
	var ids []int
	for _, candidate := range withOffers {
		for _, offer := range candidate.PrimaryProof {
			ids = append(ids, offer.ID)
		}
	}
	slices.Sort(ids)
	for i, id := range ids {
		if id != i+1 {
			t.Fatalf("proof ID unexpectedly reused: %d at index %d", id, i)
		}
	}
}

func TestGraphSemanticPrimaryProofEligibilityPreservesExistingProofAndIdentity(t *testing.T) {
	const human = "Larch Company supplied Elm Company."
	const approved = "Larch Company and Elm Company appear in the summary."
	from := graphSemanticEntity{Kind: "company", Attrs: map[string]any{"name": "Larch Company"}}
	to := graphSemanticEntity{Kind: "company", Attrs: map[string]any{"name": "Elm Company"}}
	claim := graphReviewClaim{From: from, To: to, Evidence: []graphReviewExcerpt{{Kind: "done", Quote: approved}}}
	src := graphSemanticSource{Seq: 11, Kind: "done", Text: approved, turnID: "turn"}
	src.Evidence = []graphSemanticPassage{
		{Seq: 1, Kind: "user_message", Text: human, turnID: "turn"},
		{Seq: 2, Kind: "user_message", Text: human, turnID: "turn"},
		{Seq: 3, Kind: "tool_result", Text: human, turnID: "different", whole: true},
		{Seq: 4, Kind: "tool_result", Text: human, turnID: "turn", Failed: true, whole: true},
		{Seq: 5, Kind: "tool_result", Text: human, turnID: "turn"},
		{Seq: 6, Kind: "tool_result", Text: "The report uses a different organization.", turnID: "turn", whole: true},
		{Seq: 7, Kind: "done", Text: human, turnID: "turn", whole: true},
	}
	src.Prior = []graphSemanticPassage{{Seq: 8, Kind: "user_message", Text: human, turnID: "prior"}}
	candidate := graphReviewCandidate{Operation: "assert", Assertion: &claim}
	offers := src.primaryReviewOffers("thread", candidate)
	if len(offers) != 1 || offers[0].citation.SourceRef != 1 || offers[0].citation.Quote != human || offers[0].citation.Passage == "" {
		t.Fatalf("only one exact, current, genuine passage should be offered: %+v", offers)
	}
	for _, variant := range []graphReviewCandidate{
		{Operation: "replace", Assertion: &claim},
		{Operation: "assert", edit: true, Assertion: &claim},
		{Operation: "assert"},
		{Operation: "assert", Assertion: &graphReviewClaim{From: from, To: to}},
		{Operation: "assert", Assertion: &graphReviewClaim{From: "wrong", To: to, Evidence: claim.Evidence}},
		{Operation: "assert", Assertion: &graphReviewClaim{From: from, To: to, Evidence: []graphReviewExcerpt{{Kind: "tool_result", Quote: human}}}},
		{Operation: "assert", Assertion: &graphReviewClaim{From: graphSemanticEntity{Kind: "file"}, To: to, Evidence: claim.Evidence}},
	} {
		if out := src.primaryReviewOffers("thread", variant); len(out) > 0 {
			t.Fatalf("an existing or identity-sensitive claim received alternate evidence: %+v", variant)
		}
	}
	if graphReviewIdentityTerms(graphSemanticEntity{}) != nil || graphReviewIdentityTerms(graphSemanticEntity{Kind: "company"}) != nil {
		t.Fatal("a missing catalog identity cannot generate alternate evidence")
	}
	src.Kind = "error"
	if out := src.primaryReviewOffers("thread", candidate); len(out) > 0 {
		t.Fatal("an unsuccessful terminal recap should keep its original proof rules")
	}
}

func TestGraphSemanticPrimaryFullWindowDoesNotDuplicateOrTruncateProof(t *testing.T) {
	const complete = "Public record. A material condition follows."
	const single = "The complete record has one sentence."
	window := store.GraphCitationSource{ThreadID: "thread", TurnID: "turn", Seq: 1, Text: complete}
	evidence := graphSemanticPassage{Seq: 1, whole: true}
	got := graphReviewPrimaryWindows(window, evidence)
	if len(got) != 3 || got[0].Text != complete || got[0].ID != "" || got[0].Start != 0 {
		t.Fatalf("short complete evidence must accompany the separate passages: %+v", got)
	}
	window.Text = single
	got = graphReviewPrimaryWindows(window, evidence)
	if len(got) != 1 || got[0].ID == "" {
		t.Fatalf("an exact sentence selector already represents the complete result: %+v", got)
	}
	window.Text = strings.Repeat("证", graphReviewPrimaryFull/3+1)
	got = graphReviewPrimaryWindows(window, evidence)
	if len(got) < 2 || slices.ContainsFunc(got, func(part store.GraphCitationPassage) bool { return part.ID == "" }) {
		t.Fatalf("the maximum full window is a UTF-8 byte count: %+v", got)
	}
	evidence.whole = false
	window.Text = complete
	got = graphReviewPrimaryWindows(window, evidence)
	if len(got) != 2 || slices.ContainsFunc(got, func(part store.GraphCitationPassage) bool { return part.ID == "" }) {
		t.Fatalf("an incomplete excerpt cannot become a complete proof: %+v", got)
	}
}
