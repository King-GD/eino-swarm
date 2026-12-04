package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticTimelineUsesCurrentEvidenceAndPreservesReplacedFindings(t *testing.T) {
	const stagedFact = "A draft export uses the provisional dataset."
	const stagedWork = "Review the draft export after its run."
	const withdrawal = "The provisional export was abandoned. Cancel its review."
	const verification = "The published dashboard covers the second quarter. Validation passed."
	var firstID string
	var draftEvidence, requestEvidence, withdrawalEvidence, verificationEvidence int64
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if step != 1 || !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 3 {
			t.Error("want one generation for the three eligible rounds, skipping the legacy receipt")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if rounds[1].Status != store.TurnCancelled || len(rounds[2].Prior) == 0 || rounds[0].Existing == nil ||
			!slices.ContainsFunc(rounds[0].Existing.Links, func(l graphSemanticKnownLink) bool { return l.ID == firstID && l.Version == 1 }) ||
			!slices.ContainsFunc(rounds[2].Evidence, func(p graphSemanticPassage) bool {
				return p.Seq == verificationEvidence && p.Kind == "tool_result" && !p.Failed
			}) {
			t.Error("history, offered graph link, completion state, or exact primary result missing")
		}
		proposals := []graphSemanticProposal{
			{Source: rounds[0].Seq,
				Facts: []graphSemanticFact{{From: semanticName("draft_export"), To: semanticName("provisional_dataset"), Rel: "uses",
					Detail: "Provisional export only", Citations: semanticQuote(draftEvidence, stagedFact)}},
				Todos: []graphSemanticTodo{{TodoInput: graph.TodoInput{Title: stagedWork, Citations: semanticQuote(requestEvidence, stagedWork)}}}},
			{Source: withdrawalEvidence,
				Facts: []graphSemanticFact{{Target: &graphSemanticTarget{Source: rounds[0].Seq, Index: 0}, Status: "superseded",
					Detail: "Draft abandoned", Citations: semanticQuote(withdrawalEvidence, withdrawal)}},
				Todos: []graphSemanticTodo{{Target: &graphSemanticTarget{Source: rounds[0].Seq, Index: 0},
					TodoInput: graph.TodoInput{Status: graph.TodoSuperseded, Result: "Draft abandoned", Citations: semanticQuote(withdrawalEvidence, withdrawal)}}}},
			{Source: rounds[2].Seq, Facts: []graphSemanticFact{{ID: firstID, Version: 1, Detail: "Published dashboard covers the second quarter",
				Citations: semanticQuote(verificationEvidence, verification)}}},
		}
		graphSemanticFixtureReply(w, req, proposals)
	})
	thread, err := e.CreateThread("Check publication status", "", "")
	if err != nil {
		t.Fatal(err)
	}
	earlier := saveGraphReplaySource(t, e, thread.ID, "Record the dashboard scope", store.TurnDone)
	answer := replayFixtureEvent(t, e, earlier, store.Event{Kind: "done", Text: "The dashboard covers the first quarter."})
	oldBatch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "dashboard", Kind: "other", Attrs: map[string]any{"name": "dashboard"}},
			{Ref: "scope", Kind: "other", Attrs: map[string]any{"name": "publication_scope"}},
		},
		Links:    []graph.LinkInput{{From: "dashboard", To: "scope", Rel: "covers", Attrs: map[string]any{"detail": "First quarter"}}},
		Evidence: []graph.Evidence{{ThreadID: thread.ID, TurnID: earlier.ID, Seq: answer.Seq}},
	}
	legacyReceipt := fmt.Sprintf("%s%s:%d", store.GraphSemanticReceiptPrefix, thread.ID, answer.ID)
	old, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{
		ThreadID: thread.ID, TurnID: earlier.ID, ReceiptKey: legacyReceipt, ReceiptHash: "legacy-fixture",
	}, oldBatch)
	if err != nil || len(old.Links) != 1 {
		t.Fatalf("seed legacy observation: %+v %v", old, err)
	}
	firstID = old.Links[0].ID
	staged := saveGraphReplaySource(t, e, thread.ID, stagedWork, store.TurnDone)
	requestEvidence = replayFixtureEvent(t, e, staged, store.Event{Kind: KindUser, Text: stagedWork}).Seq
	draftEvidence = replayFixtureEvent(t, e, staged, store.Event{Kind: "done", Text: stagedFact}).Seq
	stopped := saveGraphReplaySource(t, e, thread.ID, withdrawal, store.TurnCancelled)
	withdrawalEvidence = replayFixtureEvent(t, e, stopped, store.Event{Kind: KindUser, Text: withdrawal}).Seq
	replayFixtureEvent(t, e, stopped, store.Event{Kind: "error", Err: "turn cancelled"})
	verified := saveGraphReplaySource(t, e, thread.ID, "Check the latest dashboard", store.TurnDone)
	verificationEvidence = replayFixtureReceipt(t, e, verified, `read({"file_path":"/dashboard/summary.md"})`, verification).Seq
	replayFixtureEvent(t, e, verified, store.Event{Kind: "done", Text: verification})
	for i := 0; i < 2; i++ {
		job, err := e.EnrichGraph(thread.ID)
		if err != nil {
			t.Fatal(err)
		}
		finished := waitForTurn(t, e, job.ID)
		waitSettled(t, e, thread.ID)
		if finished.Status != store.TurnDone {
			t.Fatalf("semantic replay failed: %+v", finished)
		}
	}
	current, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || current.Revision != 4 || len(current.Links) != 1 || current.Links[0].ID != firstID ||
		len(current.Todos) != 1 || current.Todos[0].Status != graph.TodoSuperseded ||
		current.Links[0].Attrs["detail"] != "Published dashboard covers the second quarter" {
		t.Fatalf("effective graph did not retain the latest supported version: %+v, err=%v", current, err)
	}
	if len(current.Links[0].Evidence) != 1 || current.Links[0].Evidence[0].Seq != verificationEvidence || current.Links[0].Evidence[0].Span == nil {
		t.Fatalf("current assertion needs its own pinpoint citation: %+v", current.Links[0])
	}
	history, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1, IncludeHistory: true})
	if err != nil || len(history.Links) != 2 || len(history.Todos) != 1 || len(requests.snapshot()) != 1 {
		t.Fatalf("history or replay idempotence lost: %+v, err=%v", history, err)
	}
	todo := history.Todos[0]
	if todo.Status != graph.TodoSuperseded || len(todo.OriginEvidence) != 1 || len(todo.Evidence) != 1 ||
		todo.OriginEvidence[0].Seq != requestEvidence || todo.Evidence[0].Seq != withdrawalEvidence {
		t.Fatalf("todo origin and later supersession must remain distinct: %+v", todo)
	}
}

func TestGraphSemanticRetryExplainsHowToReplaceRelationshipEndpoints(t *testing.T) {
	t.Run("bound endpoint change", func(t *testing.T) { checkSemanticReplacementRepair(t, false) })
	t.Run("unoffered link identity", func(t *testing.T) { checkSemanticReplacementRepair(t, true) })
}

func checkSemanticReplacementRepair(t *testing.T, unoffered bool) {
	t.Helper()
	const oldReceipt = "Daily readings go to the west office."
	const newReceipt = "The east office now receives daily readings. The west office stopped receiving them."
	var oldSource int64
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil {
			t.Error("expected source-specific semantic generation")
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		makeFact := func(target string, evidence graphSemanticSource) graphSemanticFact {
			return graphSemanticFact{From: semanticName("daily_readings"), To: semanticName(target), Rel: "sent_to",
				Citations: semanticQuote(evidence.Seq, evidence.Text)}
		}
		if step == 1 && len(rounds) == 2 {
			oldSource = rounds[0].Seq
			later := graphSemanticProposal{Source: rounds[1].Seq}
			malformed := makeFact("east_office", rounds[1])
			if unoffered {
				later.LinkEdits = []graphSemanticLinkEdit{{
					ID: "unoffered_link", Version: 1, Status: graph.LinkSuperseded,
					Detail: "Recipient changed", Citations: malformed.Citations, Replacement: &malformed,
				}}
			} else {
				malformed.Target = &graphSemanticTarget{Source: rounds[0].Seq, Index: 0}
				later.Facts = []graphSemanticFact{malformed}
			}
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{
				{Source: rounds[0].Seq, Facts: []graphSemanticFact{makeFact("west_office", rounds[0])}},
				later,
			})
			return
		}
		hint := "Validation: omit from and to when editing a stored relationship."
		if unoffered {
			hint = "earlier_facts entries in repair"
		}
		if step != 2 || len(rounds) != 1 || rounds[0].Existing == nil || len(rounds[0].Existing.Links) != 0 ||
			!strings.Contains(req.Messages[0].Content, hint) {
			t.Error("the retry must explain the refusal before publishing the group's draft relations")
			http.Error(w, "invalid repair request", http.StatusBadRequest)
			return
		}
		round := rounds[0]
		if unoffered && (round.Repair == nil || len(round.Repair.Targets) != 1 ||
			round.Repair.Targets[0].Target != (graphSemanticTarget{Source: oldSource, Index: 0}) ||
			round.Repair.Targets[0].To.Attrs["name"] != "west_office") {
			t.Error("single-item repair needs the exact earlier candidate that the correction can update")
			http.Error(w, "missing earlier target", http.StatusBadRequest)
			return
		}
		replacement := makeFact("east_office", round)
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: round.Seq, LinkEdits: []graphSemanticLinkEdit{{
			Target: &graphSemanticTarget{Source: oldSource}, Status: graph.LinkSuperseded, Detail: "Recipient changed",
			Citations: semanticQuote(round.Seq, newReceipt), Replacement: &replacement,
		}}}})
	})
	thread, err := e.CreateThread("Track reading deliveries", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, receipt := range []string{oldReceipt, newReceipt} {
		turn := saveGraphReplaySource(t, e, thread.ID, "Track the verified receiver.", store.TurnDone)
		replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: receipt})
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, IncludeHistory: true})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 2 ||
		len(view.Links) != 2 || view.Revision != 2 || !slices.ContainsFunc(view.Links, func(link store.GraphLink) bool {
		return link.Status == graph.LinkSuperseded && len(link.History) == 1
	}) {
		t.Fatalf("repair did not replace the relationship once while keeping its history: view=%+v status=%v err=%v", view, finished.Status, err)
	}
}

func TestGraphSemanticTimelineAnAssistantReportCannotSettleAnAction(t *testing.T) {
	const summary = "The review is complete."
	var pending graph.TodoResult
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 {
			http.Error(w, "unexpected replay request", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: rounds[0].Seq, Todos: []graphSemanticTodo{{
			TodoInput: graph.TodoInput{ID: pending.ID, Version: pending.Version, Status: graph.TodoDone, Result: "Review completed",
				Citations: semanticQuote(rounds[0].Seq, summary)},
		}}}})
	})
	thread, err := e.CreateThread("Verify reviewer report", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := saveGraphReplaySource(t, e, thread.ID, "Check the open review", store.TurnDone)
	replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: summary})
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Verify review"}},
	})
	if err != nil || len(seed.Todos) != 1 {
		t.Fatalf("seed pending action: %+v %v", seed, err)
	}
	pending = seed.Todos[0]
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnError || len(requests.snapshot()) != 1 || view.Revision != seed.Revision ||
		len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoOpen || view.Todos[0].Version != pending.Version {
		t.Fatalf("assistant report changed settlement: turn=%+v view=%+v error=%v", finished, view, err)
	}
}

func TestGraphSemanticTimelineUsesTheExactRecordedFileAlias(t *testing.T) {
	const short = "outputs/summary.md"
	const path = "/project/archive/outputs/summary.md"
	const result = "Updated file " + path + " (84 bytes)"
	var evidenceSeq int64
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 ||
			!slices.ContainsFunc(rounds[0].Evidence, func(p graphSemanticPassage) bool { return p.Seq == evidenceSeq && p.FilePath == path }) {
			t.Error("missing authoritative file result in semantic input")
			http.Error(w, "unexpected replay request", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: rounds[0].Seq, Facts: []graphSemanticFact{{
			From: graphSemanticEntity{Kind: "file", Attrs: map[string]any{"path": short}},
			To:   semanticName("written_summary"), Rel: "records", Detail: "Written output",
			Citations: semanticQuote(evidenceSeq, result),
		}}}})
	})
	thread, err := e.CreateThread("Write summary", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := saveGraphReplaySource(t, e, thread.ID, "Save the summary", store.TurnDone)
	receipt := replayFixtureReceipt(t, e, turn, `write({"file_path":"`+short+`"})`, result)
	evidenceSeq = receipt.Seq
	replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: "Saved the summary."})
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID}, fileGraphBatch(path))
	if err != nil || len(seed.Subjects) != 1 {
		t.Fatalf("seed observed file %v %v", seed, err)
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].FromID != seed.Subjects[0].ID {
		t.Fatalf("exact path alias should reuse the observed file: turn=%+v view=%+v error=%v", finished, view, err)
	}
}

func TestGraphSemanticTimelineCitesACorrectionBeyondThePrefixBudget(t *testing.T) {
	const correction = "已核对，展期只适用于第二期。"
	prefix := strings.Repeat("草", graphSemanticExcerpt+100)
	var seq int64
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 ||
			strings.Contains(rounds[0].Text, correction) ||
			!slices.ContainsFunc(rounds[0].Evidence, func(p graphSemanticPassage) bool { return p.Seq == -seq && strings.Contains(p.Text, correction) }) {
			t.Error("the last correction was omitted by prefix truncation")
			http.Error(w, "unexpected replay request", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: seq, Facts: []graphSemanticFact{{
			From: semanticName("extension"), To: semanticName("second_period"), Rel: "applies_to", Detail: "Second period only",
			Citations: semanticQuote(-seq, correction),
		}}}})
	})
	thread, err := e.CreateThread("Review a long report", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := saveGraphReplaySource(t, e, thread.ID, "Preserve the final qualification", store.TurnDone)
	seq = replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: prefix + correction}).Seq
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(view.Links) != 1 || len(view.Links[0].Evidence) != 1 {
		t.Fatalf("tail evidence was lost: turn=%+v view=%+v error=%v", finished, view, err)
	}
	evidence := view.Links[0].Evidence[0]
	if evidence.Seq != seq || evidence.Span == nil || evidence.Span.Start != len(prefix) || evidence.Span.End != len(prefix+correction) {
		t.Fatalf("tail evidence lost the actual event identity or UTF-8 byte offsets: %+v", evidence)
	}
}

func TestGraphSemanticTimelineUsesEvidenceBeforeAnEmptyCompletion(t *testing.T) {
	for _, withFallback := range []bool{false, true} {
		name := "terminal only"
		if withFallback {
			name = "earlier assistant text"
		}
		t.Run(name, func(t *testing.T) {
			const requestText = "Check whether the monthly report exists."
			const receiptText = "The monthly report contains its expected summary."
			var sourceSeq, receiptSeq, requestSeq, lateSeq int64
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var rounds []graphSemanticSource
				if step != 1 || !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 {
					t.Error("the successful empty-completion turn must reach the model once")
					http.Error(w, "unexpected replay request", http.StatusBadRequest)
					return
				}
				if rounds[0].Seq != sourceSeq || !slices.ContainsFunc(rounds[0].Evidence, func(p graphSemanticPassage) bool { return p.Seq == requestSeq }) ||
					!slices.ContainsFunc(rounds[0].Evidence, func(p graphSemanticPassage) bool { return p.Seq == receiptSeq }) ||
					slices.ContainsFunc(rounds[0].Evidence, func(p graphSemanticPassage) bool { return p.Seq == lateSeq }) {
					t.Error("terminal boundary lost the requested evidence or admitted an event after completion")
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: sourceSeq, Facts: []graphSemanticFact{{
					From: semanticName("monthly_report"), To: semanticName("expected_summary"), Rel: "contains",
					Citations: semanticQuote(receiptSeq, receiptText),
				}}}})
			})
			thread, err := e.CreateThread("Check report", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := saveGraphReplaySource(t, e, thread.ID, requestText, store.TurnDone)
			requestSeq = replayFixtureEvent(t, e, turn, store.Event{Kind: KindUser, Text: requestText}).Seq
			if withFallback {
				sourceSeq = replayFixtureEvent(t, e, turn, store.Event{Kind: "agent_message", Text: "Checking the report."}).Seq
			}
			receiptSeq = replayFixtureReceipt(t, e, turn, `read({"file_path":"/reports/monthly.txt"})`, receiptText).Seq
			terminal := replayFixtureEvent(t, e, turn, store.Event{Kind: "done"})
			if !withFallback {
				sourceSeq = terminal.Seq
			}
			replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_call", ToolCallID: "late", Text: `read({"file_path":"/reports/late.txt"})`})
			lateSeq = replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_result", ToolCallID: "late", Text: "Late output after the terminal event"}).Seq
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 || len(view.Links) != 1 ||
				len(view.Links[0].Evidence) != 1 || view.Links[0].Evidence[0].Seq != receiptSeq {
				t.Fatalf("primary evidence for silent completion was lost: turn=%+v view=%+v err=%v", finished, view, err)
			}
		})
	}
}

func TestGraphSemanticReplayPagesPastSilentRoundsWithoutModelCalls(t *testing.T) {
	const text = "The addendum covers the second quarter."
	var sourceSeq int64
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if step != 1 || !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil ||
			len(rounds) != 1 || rounds[0].Seq != sourceSeq {
			t.Error("rounds without citable text must be skipped even when they fill a page")
			http.Error(w, "unexpected replay request", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: sourceSeq, Facts: []graphSemanticFact{{
			From: semanticName("addendum"), To: semanticName("second_quarter"), Rel: "covers", Citations: semanticQuote(sourceSeq, text),
		}}}})
	})
	thread, err := e.CreateThread("Review old reports", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for range 34 {
		turn := saveGraphReplaySource(t, e, thread.ID, "", store.TurnDone)
		replayFixtureEvent(t, e, turn, store.Event{Kind: "done"})
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	if finished.Status != store.TurnDone || len(requests.snapshot()) != 0 {
		t.Fatalf("silent pages should return successfully without provider requests: %+v", finished)
	}
	turn := saveGraphReplaySource(t, e, thread.ID, "Record the scope", store.TurnDone)
	sourceSeq = replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: text}).Seq
	job, err = e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished = waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 || len(view.Links) != 1 {
		t.Fatalf("later graph source was lost behind a page of silence: turn=%+v view=%+v err=%v", finished, view, err)
	}
}

func semanticName(name string) graphSemanticEntity {
	return graphSemanticEntity{Kind: "other", Attrs: map[string]any{"name": name}}
}

func semanticQuote(ref int64, quote string) []graph.Citation {
	return []graph.Citation{{SourceRef: ref, Quote: quote}}
}
