package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func replayFixtureEvent(t *testing.T, e *Engine, turn *store.Turn, event store.Event) store.Event {
	t.Helper()
	event.ThreadID, event.TurnID = turn.ThreadID, turn.ID
	if event.AgentID == "" {
		event.AgentID = swarm.DefaultManagerID
	}
	if err := e.store.AppendEvent(&event); err != nil {
		t.Fatal(err)
	}
	return event
}

func replayFixtureReceipt(t *testing.T, e *Engine, turn *store.Turn, call, result string) store.Event {
	t.Helper()
	replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_call", ToolCallID: "reused-id", Text: call})
	return replayFixtureEvent(t, e, turn, store.Event{Kind: "tool_result", ToolCallID: "reused-id", Text: result})
}

func TestLocalGraphReplayOnlyAddsFreshPairedCompletedEvidence(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("local replay invoked the model")
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("Local graph replay", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, th.ID, "Initial findings", store.TurnDone)
	ev := replayFixtureReceipt(t, e, source, `web_fetch({"url":"https://docs.example.test/guide#section"})`, "Retrieved the guide text.")
	if _, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: th.ID, TurnID: source.ID}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Preserve the already committed work"}},
	}); err != nil {
		t.Fatal(err)
	}
	failed := saveGraphReplaySource(t, e, th.ID, "Failed attempt", store.TurnError)
	replayFixtureReceipt(t, e, failed, `web_fetch({"url":"https://excluded.example.test/failed"})`, "Partial text.")
	ambiguous := saveGraphReplaySource(t, e, th.ID, "Ambiguous attempts", store.TurnDone)
	replayFixtureEvent(t, e, ambiguous, store.Event{Kind: "tool_call", ToolCallID: "reused-id", Text: `web_fetch({"url":"https://excluded.example.test/first"})`})
	replayFixtureReceipt(t, e, ambiguous, `web_fetch({"url":"https://excluded.example.test/second"})`, "Ambiguous result.")
	mismatched := saveGraphReplaySource(t, e, th.ID, "Earlier worker generation", store.TurnDone)
	replayFixtureEvent(t, e, mismatched, store.Event{Kind: "tool_call", ToolCallID: "same", AgentID: "worker", WorkerGeneration: 1, Text: `web_fetch({"url":"https://excluded.example.test/stale"})`})
	replayFixtureEvent(t, e, mismatched, store.Event{Kind: "tool_result", ToolCallID: "same", AgentID: "worker", WorkerGeneration: 2, Text: "Wrong generation."})

	e.cfg.Models.Providers = nil
	e.pool = provider.New(e.cfg)
	run := func(wantRevision int64) store.GraphView {
		t.Helper()
		turn, err := e.ExtractGraph(th.ID, false, "")
		if err != nil {
			t.Fatal(err)
		}
		finished := waitForTurn(t, e, turn.ID)
		waitSettled(t, e, th.ID)
		calls, err := e.store.ListLLMCalls(turn.ID)
		if err != nil || len(calls) != 0 || finished.Status != store.TurnDone || finished.GraphReplayMode != graphReplayLocal {
			t.Fatalf("zero-model operation failed: status=%s error=%q model calls=%d read err=%v", finished.Status, finished.Error, len(calls), err)
		}
		view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
		if err != nil || view.Revision != wantRevision || len(view.Todos) != 1 {
			t.Fatalf("unexpected revision or lost prior records: %+v err=%v", view, err)
		}
		return view
	}
	view := run(3)
	host := slices.IndexFunc(view.Links, func(link store.GraphLink) bool { return link.Rel == "has_host" })
	if len(view.Subjects) != 2 || host < 0 || len(view.Links) != 2 || len(view.Links[host].Evidence) != 1 ||
		view.Links[host].Evidence[0].Seq != ev.Seq || view.Links[host].Evidence[0].TurnID != source.ID {
		t.Fatalf("missing original evidence or included a rejected receipt: %+v", view)
	}
	run(3)
	later := saveGraphReplaySource(t, e, th.ID, "Write a result", store.TurnDone)
	replayFixtureReceipt(t, e, later, `write({"file_path":"notes.md","content":"new"})`, "Updated file /workspace/results/notes.md (3 bytes)")
	view = run(4)
	if len(view.Subjects) != 3 || len(view.Links) != 3 || len(requests.snapshot()) != 0 || connectedComponents(view) != 1 {
		t.Fatalf("incremental replay changed existing records: %+v", view)
	}
}

func TestLocalGraphReplayUsesOnlyIdentifiableFileReceipts(t *testing.T) {
	tests := []struct{ call, result, want string }{
		{`read({"file_path":"guide.md","base_dir":"/workspace/notes"})`, "encoding=utf-8 path=guide.md offset=1 limit=20\n1|text", "/workspace/notes/guide.md"},
		{`read({"file_path":"guide.md"})`, "encoding=utf-8 path=guide.md offset=1 limit=20\n1|text", ""},
		{`read({"file_path":"/workspace/guide.md"})`, "error: file does not exist", ""},
		{`read({"file_path":"/workspace/exact.md "})`, "encoding=utf-8 path=/workspace/exact.md  offset=1 limit=20", ""},
		{`edit({"file_path":"/workspace/guide.md"})`, "ok: replaced block in /workspace/guide.md", "/workspace/guide.md"},
		{`edit({"file_path":"/workspace/guide.md"})`, "ok: patched /workspace/another.md", ""},
		{`write({"file_path":"guide.md"})`, "Updated file /workspace/guide (draft).md (20 bytes)", "/workspace/guide (draft).md"},
		{`write({"file_path":"guide.md"})`, "Updated file C:\\work\\guide.md (20 bytes)", "C:/work/guide.md"},
		{`write({"file_path":"guide.md"})`, "Updated file /workspace/guide.md (invalid bytes)", ""},
	}
	for _, tt := range tests {
		receipt := store.GraphReplayReceipt{CallText: tt.call, Text: tt.result}
		if got := replayReceiptFile(receipt); got != tt.want {
			t.Errorf("source %q = %q, want %q", tt.call, got, tt.want)
		}
	}
}

func TestLocalGraphReplayFindsEvidenceAfterAFullPageOfUnusableReceipts(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Paged tool receipts", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Skipping a whole page of results must still advance the source cursor.
	unusable := []struct{ call, result string }{
		{`web_fetch({"url":"https://example.test/page"})`, "Error: request failed"},
		{`web_fetch({"url":)`, "No recorded request address."},
		{`web_fetch({"url":"https://local/page"})`, "Host has no public identity."},
		{`web_fetch({"url":"https://fixture:secret@docs.example.test/private"})`, "Result cited a credential-bearing target."},
		{`web_fetch({"url":"https://docs.example.test/?key=secret"})`, "Result cited a query-bearing target."},
		{`web_fetch({"url":"https:/path-without-host"})`, "Result did not establish a host."},
		{`web_fetch({"url":"https://docs.example.test/"})`, ""},
	}
	for i := range 34 {
		source := saveGraphReplaySource(t, e, th.ID, "Look up a reference", store.TurnDone)
		receipt := unusable[i%len(unusable)]
		replayFixtureReceipt(t, e, source, receipt.call, receipt.result)
	}
	found := saveGraphReplaySource(t, e, th.ID, "Read the recorded reference", store.TurnDone)
	want := replayFixtureReceipt(t, e, found, `web_fetch({"url":"https://203.0.113.5/reference"})`, "Archived page content.")
	job, err := e.ExtractGraph(th.ID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	view := measureReplayGraph(t, e, th.ID, job.ID, time.Now(), new(time.Duration))
	waitSettled(t, e, th.ID)
	host := slices.IndexFunc(view.Links, func(link store.GraphLink) bool { return link.Rel == "has_host" })
	if view.Revision != 2 || len(view.Subjects) != 2 || len(view.Links) != 2 || host < 0 {
		t.Fatalf("later receipt did not form the only committed relationship: %+v", view)
	}
	names := map[string]string{}
	for _, subject := range view.Subjects {
		names[subject.ID] = subject.Name
	}
	link := view.Links[host]
	if names[link.FromID] != "https://203.0.113.5/reference" || names[link.ToID] != "203.0.113.5" ||
		len(link.Evidence) != 1 || link.Evidence[0].TurnID != found.ID || link.Evidence[0].Seq != want.Seq {
		t.Fatalf("relationship did not cite its original fetch: %+v", link)
	}
}

func TestLocalGraphReplayResumesAfterClearWithoutLosingCommittedReceipts(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Resume local graph", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		source := saveGraphReplaySource(t, e, th.ID, "Finish a file", store.TurnDone)
		replayFixtureReceipt(t, e, source, `write({"file_path":"result.md"})`, fmt.Sprintf("Updated file /workspace/result-%d.md (3 bytes)", i))
	}
	job := &store.Turn{ThreadID: th.ID, GraphTools: true, GraphReplay: true, GraphClear: true, GraphReplayMode: graphReplayLocal}
	if err := e.store.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	if err := e.clearGraphForReplay(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	receipts, err := e.store.GraphReplayReceipts(t.Context(), job, store.GraphReplayReceipt{}, []string{"write"}, 1)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("read first page: %v (%d source receipts)", err, len(receipts))
	}
	r := receipts[0]
	// On startup the older writer may have left only its original direct pair.
	// Recovering that receipt must keep the file ID and avoid a changed-body conflict.
	batch := graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "file", Kind: "file", Attrs: map[string]any{"path": "/workspace/result-0.md"}},
		{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": "/workspace"}},
	}, Links: []graph.LinkInput{{From: "file", To: "directory", Rel: "in_directory"}},
		Evidence: []graph.Evidence{{ThreadID: th.ID, TurnID: r.TurnID, Seq: r.Seq}}}
	if _, _, err := e.applyReplayBatch(t.Context(), store.GraphCaller{ThreadID: th.ID, TurnID: job.ID, ReceiptKey: r.Key(th.ID)}, batch); err != nil {
		t.Fatal(err)
	}
	before, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || before.Revision != 2 || len(before.Subjects) != 1 || len(before.Links) != 0 {
		t.Fatalf("old pair's effective snapshot: %+v %v", before, err)
	}
	snapshot, err := e.loadRestoreSnapshot(t.Context(), th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed, err := e.resumeOrphanedTurn(t.Context(), *job, snapshot); err != nil || resumed != 1 {
		t.Fatalf("resume graph replay: resumed=%d err=%v", resumed, err)
	}
	after := measureReplayGraph(t, e, th.ID, job.ID, time.Now(), new(time.Duration))
	kept := slices.ContainsFunc(after.Subjects, func(subject store.GraphSubject) bool { return subject.ID == before.Subjects[0].ID })
	if after.Revision != 4 || len(after.Subjects) != 2 || len(after.Links) != 1 || !kept || connectedComponents(after) != 1 {
		t.Fatalf("restore rewrote the already visible batch: before=%+v after=%+v", before, after)
	}
}

func TestGraphSemanticReplayRefusesEvidenceOutsideTheCurrentRequest(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: 99999, Todos: []graphSemanticTodo{{TodoInput: graph.TodoInput{Title: "Write unsupported work"}}}}})
	})
	th, err := e.CreateThread("Semantic citation scope", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, th.ID, "Collect local findings", store.TurnDone)
	replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "The notes identify a pending review."})
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnError || !strings.Contains(finished.Error, "outside this request") ||
		len(requests.snapshot()) != 1 || view.Revision != 0 {
		t.Fatalf("foreign evidence changed the graph: status=%s failure=%q revision=%d err=%v", finished.Status, finished.Error, view.Revision, err)
	}
}

func TestGraphSemanticReplaySkipsModelWhenNoCompletedAnswerExists(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, _ int, _ scheduleCompletionRequest) {
		t.Error("no completed answer should be sent to the model")
		http.Error(w, "unexpected generation request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("No complete excerpts", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, th.ID, "Record the result.", store.TurnError)
	replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "This source turn failed."})
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	if finished.Status != store.TurnDone || len(requests.snapshot()) != 0 {
		t.Fatalf("expected an empty, model-free result: status=%s requests=%d", finished.Status, len(requests.snapshot()))
	}
}

func TestGraphSemanticReplayResubmitsOnlyAnswersWithoutAWriteReceipt(t *testing.T) {
	answers := []string{"First saved finding.", "Second saved finding.", "Third saved finding."}
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil {
			t.Error("expected semantic generation")
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		switch {
		case step == 1 && len(sources) == 3 &&
			sources[0].Text == answers[0] && sources[1].Text == answers[1] && sources[2].Text == answers[2]:
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{
				companyGraphFixtureProposal(sources[1].Seq, "Cedar Works", "Fir Labs"),
			})
		case step == 2 && len(sources) == 2 && sources[0].Text == answers[0] && sources[1].Text == answers[2]:
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{
				companyGraphFixtureProposal(sources[0].Seq, "Pine Works", "Elm Labs"),
				companyGraphFixtureProposal(sources[1].Seq, "Maple Works", "Oak Labs"),
			})
		default:
			t.Errorf("unexpected generation step %d with %d excerpts", step, len(sources))
			http.Error(w, "unexpected generation request", http.StatusForbidden)
		}
	})
	th, err := e.CreateThread("Supplement unapplied graph sources", "", "")
	if err != nil {
		t.Fatal(err)
	}
	original := make(map[int64]string, len(answers))
	for _, answer := range answers {
		source := saveGraphReplaySource(t, e, th.ID, "Record the finding.", store.TurnDone)
		receipt := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: answer})
		original[receipt.Seq] = source.ID
	}
	run := func(wantRequests, wantLinks int) store.GraphView {
		t.Helper()
		job, err := e.EnrichGraph(th.ID)
		if err != nil {
			t.Fatal(err)
		}
		finished := waitForTurn(t, e, job.ID)
		waitSettled(t, e, th.ID)
		view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
		if err != nil || finished.Status != store.TurnDone || len(view.Links) != wantLinks || len(requests.snapshot()) != wantRequests {
			t.Fatalf("unexpected enrichment: status=%s error=%q links=%d requests=%d err=%v",
				finished.Status, finished.Error, len(view.Links), len(requests.snapshot()), err)
		}
		return view
	}
	first := run(1, 1)
	repeated := run(2, 3)
	complete := run(2, 3)
	firstLinkRetained := slices.ContainsFunc(repeated.Links, func(link store.GraphLink) bool {
		return link.ID == first.Links[0].ID
	})
	if first.Revision != 1 || repeated.Revision != 3 || repeated.Revision != complete.Revision || !firstLinkRetained {
		t.Fatalf("repeat did not preserve the committed source: first revision=%d repeated=%d complete=%d",
			first.Revision, repeated.Revision, complete.Revision)
	}
	for _, link := range complete.Links {
		if len(link.Evidence) != 1 {
			t.Fatalf("expected one original evidence citation: %+v", link)
		}
		ev := link.Evidence[0]
		if turnID, ok := original[ev.Seq]; !ok || ev.ThreadID != th.ID || turnID != ev.TurnID || ev.Unavailable {
			t.Fatalf("unexpected original evidence citation: %+v", ev)
		}
		delete(original, ev.Seq)
	}
}

func TestGraphSemanticReplayValidatesTheModelResponseBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name, content, failure, finishReason string
		retry                                bool
	}{
		{"malformed twice", `{"proposals":[`, "enrichment returned malformed JSON", "stop", true},
		{"foreign citation on retry", `{"proposals":[{"source":99999,"todos":[{"title":"Unsupported action"}]}]}`, "outside this request", "stop", true},
		{"output limit on retry", `{"proposals":[]}`, swarm.ErrOutputBudget.Error(), "length", true},
		{"missing array", `{}`, "requires a proposals array", "stop", false},
		{"duplicate source", `{"proposals":[{"source":%[1]d,"todos":[{"title":"Follow up"}]},{"source":%[1]d}]}`, "duplicate source", "stop", false},
		{"fenced JSON", "```json\n{\"proposals\":[{\"source\":%[1]d,\"todos\":[{\"title\":\"Follow up\",\"citations\":[{\"source_ref\":%[1]d,\"quote\":\"One follow-up remains.\"}]}]}]}\n```", "", "stop", false},
		{"unexpected tool call", "", "requires JSON text", "stop", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
					t.Error("expected a single excerpt")
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				if tc.retry && step == 1 {
					writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"proposals":[`}, "stop")
					return
				}
				if tc.content == "" {
					graphToolCall(w, req, "unexpected", ToolUpdateGraph, `{"todos":[{"title":"Follow up"}]}`)
					return
				}
				content := tc.content
				if strings.Contains(content, "%") {
					content = fmt.Sprintf(content, sources[0].Seq)
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": content}, tc.finishReason)
			})
			th, err := e.CreateThread("Semantic proposal validation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, th.ID, "Record the result.", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "One follow-up remains."})
			job, err := e.EnrichGraph(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, th.ID)
			view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
			wantRequests := 1
			if tc.retry {
				wantRequests++
			}
			if err != nil || len(requests.snapshot()) != wantRequests {
				t.Fatalf("expected %d generations: err=%v requests=%d", wantRequests, err, len(requests.snapshot()))
			}
			if tc.failure == "" {
				if finished.Status != store.TurnDone || len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoOpen {
					t.Fatalf("expected one open action: status=%s todos=%+v", finished.Status, view.Todos)
				}
			} else if finished.Status != store.TurnError || !strings.Contains(finished.Error, tc.failure) || view.Revision != 0 {
				t.Fatalf("invalid output changed the graph: status=%s error=%q revision=%d", finished.Status, finished.Error, view.Revision)
			}
		})
	}
}

func TestGraphSemanticReplaySplitsExhaustedBatchAndKeepsLaterSources(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		wantGroupSizes := []int{4, 2, 1, 1, 1, 2}
		wantTokens := graphSemanticTokens
		if step == 4 {
			wantTokens *= 2
		}
		var sources []graphSemanticSource
		if step > len(wantGroupSizes) || !isGraphSemanticFixtureRequest(req) || len(req.Tools) != 0 || req.MaxTokens != wantTokens ||
			json.Unmarshal([]byte(req.Messages[len(req.Messages)-1].Content), &sources) != nil || len(sources) != wantGroupSizes[step-1] {
			t.Errorf("unexpected generation step %d: excerpts=%d tokens=%d", step, len(sources), req.MaxTokens)
			http.Error(w, "invalid generation request", http.StatusBadRequest)
			return
		}
		if step <= 4 {
			// Even valid-looking partial text from an exhausted response must not commit.
			writeContextFlowReply(w, req.Stream, map[string]any{"content": fmt.Sprintf(`{"proposals":[{"source":%d,"todos":["partial output"]}]}`, sources[0].Seq)}, "length")
			return
		}
		proposals := make([]graphSemanticProposal, 0, len(sources))
		for _, source := range sources {
			proposals = append(proposals, companyGraphFixtureProposal(source.Seq, source.Text, "Review Group"))
		}
		graphSemanticFixtureReply(w, req, proposals)
	})
	th, err := e.CreateThread("Semantic budget recovery", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for i := 1; i <= 4; i++ {
		source := saveGraphReplaySource(t, e, th.ID, "Record the completed work.", store.TurnDone)
		event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: fmt.Sprintf("Pending action %d", i)})
		seqs = append(seqs, event.Seq)
	}
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	if finished.Status != store.TurnError || !strings.Contains(finished.Error, fmt.Sprintf("source %d", seqs[0])) || len(requests.snapshot()) != 6 {
		t.Fatalf("expected one failed source after bounded retries: status=%s failure=%q requests=%d", finished.Status, finished.Error, len(requests.snapshot()))
	}
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || len(view.Links) != 3 || len(view.Todos) != 0 {
		t.Fatalf("expected three later commits: revision=%d links=%d todos=%d err=%v", view.Revision, len(view.Links), len(view.Todos), err)
	}
	var got []int64
	for _, link := range view.Links {
		if len(link.Evidence) != 1 || link.Evidence[0].ThreadID != th.ID {
			t.Fatalf("expected original answer evidence: %+v", link)
		}
		got = append(got, link.Evidence[0].Seq)
	}
	slices.Sort(got)
	if !slices.Equal(got, seqs[1:]) {
		t.Fatalf("committed evidence = %v, want %v", got, seqs[1:])
	}
	notices := graphSemanticRetryTrace(t, e, job.ID)
	wantActions := []string{"split_batch", "split_batch", "raise_output_budget"}
	wantSizes := []int{4, 2, 1}
	if len(notices) != len(wantActions) {
		t.Fatalf("unexpected budget retry trace: %+v", notices)
	}
	for i, notice := range notices {
		if notice.Action != wantActions[i] || notice.Reason != "output_limit" || len(notice.SourceSeqs) != wantSizes[i] {
			t.Fatalf("unexpected budget retry trace: %+v", notices)
		}
	}
	if notices[2].Tokens != 2*graphSemanticTokens {
		t.Fatalf("trace lost the increased budget: %+v", notices[2])
	}
}

func TestGraphSemanticReplayStopsOnProviderRefusalInEitherHalf(t *testing.T) {
	for _, refuse := range []int{2, 3} {
		t.Run(fmt.Sprint(refuse), func(t *testing.T) {
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				switch step {
				case 1:
					writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "length")
				case refuse:
					http.Error(w, "provider access refused", http.StatusForbidden)
				default:
					graphSemanticFixtureReply(w, req, []graphSemanticProposal{})
				}
			})
			th, err := e.CreateThread("Semantic provider refusal after split", "", "")
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				source := saveGraphReplaySource(t, e, th.ID, "Record the result.", store.TurnDone)
				replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: "Review remains open."})
			}
			job, err := e.EnrichGraph(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, th.ID)
			if finished.Status != store.TurnError || len(requests.snapshot()) != refuse {
				t.Fatalf("expected generation to stop on refusal: status=%s requests=%d", finished.Status, len(requests.snapshot()))
			}
		})
	}
}

func TestGraphSemanticReplayRepairsOnlyTheSourceWithAnInvalidLink(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil {
			t.Error("expected semantic extraction")
			http.Error(w, "invalid generation request", http.StatusBadRequest)
			return
		}
		if step == 1 && len(sources) == 2 {
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{
				companyGraphFixtureProposal(sources[0].Seq, "Birch Labs", "birch labs"),
				companyGraphFixtureProposal(sources[1].Seq, "Cedar Labs", "Fir Labs"),
			})
			return
		}
		if step == 2 && len(sources) == 1 && sources[0].Text == "Birch Labs acquired Elm Labs." &&
			strings.Contains(req.Messages[0].Content, "Repair only facts[0]") {
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{companyGraphFixtureProposal(sources[0].Seq, "Birch Labs", "Elm Labs")})
			return
		}
		t.Errorf("unexpected repair request step %d for %d excerpts", step, len(sources))
		http.Error(w, "invalid repair request", http.StatusBadRequest)
	})
	th, err := e.CreateThread("Semantic identity repair", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, answer := range []string{"Birch Labs acquired Elm Labs.", "Cedar Labs acquired Fir Labs."} {
		source := saveGraphReplaySource(t, e, th.ID, "Capture the relationship.", store.TurnDone)
		event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: answer})
		seqs = append(seqs, event.Seq)
	}
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 2 || view.Revision != 2 ||
		len(view.Subjects) != 4 || len(view.Links) != 2 {
		t.Fatalf("expected two complete source batches: status=%s failure=%q view=%+v err=%v", finished.Status, finished.Error, view, err)
	}
	var got []int64
	for _, link := range view.Links {
		if len(link.Evidence) != 1 || link.Evidence[0].ThreadID != th.ID || link.FromID == link.ToID {
			t.Fatalf("expected distinct linked identities with the original source: %+v", link)
		}
		got = append(got, link.Evidence[0].Seq)
	}
	slices.Sort(got)
	if !slices.Equal(got, seqs) {
		t.Fatalf("committed evidence = %v, want %v", got, seqs)
	}
	notices := graphSemanticRetryTrace(t, e, job.ID)
	if len(notices) != 1 || notices[0].Reason != "graph_validation" || !slices.Equal(notices[0].SourceSeqs, seqs[:1]) {
		t.Fatalf("invalid link retry must cite only its source: %+v", notices)
	}
}

// All arms receive the same recorded answers and receipts. A fixed delay on
// actual HTTP model requests makes the measurement repeatable offline.
func TestGraphReplaySameHistoryLatencyAndEvidenceCoverage(t *testing.T) {
	const (
		webAnswer     = "The guide is at https://docs.example.test/guide."
		fileAnswer    = "The report was written to /workspace/results/report.md."
		companyAnswer = "Northwind Labs acquired Cedar Works."
	)
	for _, arm := range []struct {
		name                                          string
		modelCalls, supportedSubjects, supportedLinks int
		totalSubjects, totalLinks                     int
	}{{"local", 0, 3, 2, 3, 3}, {"local_then_semantic", 2, 5, 3, 5, 4}} {
		t.Run(arm.name, func(t *testing.T) {
			e, _ := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				time.Sleep(40 * time.Millisecond)
				if isGraphSemanticFixtureRequest(req) {
					if req.Stream || len(req.Tools) != 0 || req.MaxTokens != graphSemanticTokens {
						t.Errorf("unbounded semantic request: stream=%v tools=%d max=%d", req.Stream, len(req.Tools), req.MaxTokens)
					}
					var sources []graphSemanticSource
					last := req.Messages[len(req.Messages)-1]
					if err := json.Unmarshal([]byte(last.Content), &sources); err != nil || len(sources) != 3 || sources[2].Text != companyAnswer {
						t.Errorf("expected three bounded original excerpts: %+v, %v", sources, err)
						http.Error(w, "bad sources", http.StatusBadRequest)
						return
					}
					graphSemanticFixtureReply(w, req, []graphSemanticProposal{companyGraphFixtureProposal(sources[2].Seq, "Northwind Labs", "Cedar Works")})
					return
				}
				t.Errorf("unexpected non-semantic model request %d", step)
				http.Error(w, "unexpected request", http.StatusBadRequest)
			}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
				time.Sleep(40 * time.Millisecond)
				acceptGraphReviewFixture(t, w, req)
			})
			th, err := e.CreateThread("Identical replay corpus", "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer waitSettled(t, e, th.ID)
			answers := []string{webAnswer, fileAnswer, companyAnswer}
			evidenceByName := map[string]int64{}
			for i, answer := range answers {
				source := saveGraphReplaySource(t, e, th.ID, "Record the completed work.", store.TurnDone,
					store.Message{Role: string(schema.Assistant), Content: answer})
				event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: answer})
				switch i {
				case 0:
					ev := replayFixtureReceipt(t, e, source, `web_fetch({"url":"https://docs.example.test/guide"})`, "Retrieved the guide text.")
					evidenceByName["https://docs.example.test/guide"], evidenceByName["docs.example.test"] = ev.Seq, ev.Seq
				case 1:
					ev := replayFixtureReceipt(t, e, source, `write({"file_path":"report.md"})`, "Updated file /workspace/results/report.md (24 bytes)")
					evidenceByName["/workspace/results/report.md"] = ev.Seq
				case 2:
					evidenceByName["Northwind Labs"], evidenceByName["Cedar Works"] = event.Seq, event.Seq
				}
			}
			start := time.Now()
			turn, err := e.ExtractGraph(th.ID, false, "")
			if err != nil {
				t.Fatal(err)
			}
			var first time.Duration
			view := measureReplayGraph(t, e, th.ID, turn.ID, start, &first)
			localCalls, err := e.store.ListLLMCalls(turn.ID)
			if err != nil || len(localCalls) != 0 {
				t.Fatalf("local replay sent model requests: %d, %v", len(localCalls), err)
			}
			modelCalls := len(localCalls)
			if arm.name == "local_then_semantic" {
				turn, err = e.EnrichGraph(th.ID)
				if err != nil {
					t.Fatal(err)
				}
				view = measureReplayGraph(t, e, th.ID, turn.ID, start, &first)
				enrichmentCalls, err := e.store.ListLLMCalls(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				modelCalls += len(enrichmentCalls)
			}
			wall := time.Since(start)
			if first == 0 || modelCalls != arm.modelCalls || len(view.Subjects) != arm.totalSubjects || len(view.Links) != arm.totalLinks {
				t.Fatalf("measurement did not meet fixture: first=%v calls=%d view=%+v", first, modelCalls, view)
			}
			grounded := func(evidence []graph.Evidence, seq int64) bool {
				return len(evidence) == 1 && seq > 0 && !evidence[0].Unavailable && evidence[0].ThreadID == th.ID && evidence[0].Seq == seq
			}
			byID := map[string]int64{}
			names := map[string]string{}
			expectedLinks := map[[3]string]bool{
				{"https://docs.example.test/guide", "docs.example.test", "has_host"}:      true,
				{"https://docs.example.test/guide", "docs.example.test", "recorded_with"}: true,
				{"/workspace/results/report.md", "docs.example.test", "recorded_with"}:    true,
				{"Northwind Labs", "Cedar Works", "acquired"}:                             true,
			}
			subjects, links := 0, 0
			for _, sub := range view.Subjects {
				seq := evidenceByName[sub.Name]
				if seq == 0 {
					t.Errorf("unexpected subject %q", sub.Name)
				}
				if grounded(sub.Evidence, seq) {
					subjects++
				}
				byID[sub.ID] = seq
				names[sub.ID] = sub.Name
			}
			for _, link := range view.Links {
				if !expectedLinks[[3]string{names[link.FromID], names[link.ToID], link.Rel}] {
					t.Errorf("unexpected link %q -> %q (%s)", names[link.FromID], names[link.ToID], link.Rel)
				}
				if grounded(link.Evidence, byID[link.FromID]) && byID[link.FromID] == byID[link.ToID] {
					links++
				}
			}
			if subjects != arm.supportedSubjects || links != arm.supportedLinks {
				t.Fatalf("grounded subjects=%d links=%d; graph=%+v", subjects, links, view)
			}
			t.Logf("first_readable=%.1fms total=%.1fms model_calls=%d grounded_subjects=%d/5 grounded_links=%d/3",
				float64(first)/float64(time.Millisecond), float64(wall)/float64(time.Millisecond), modelCalls, subjects, links)
		})
	}
}

func measureReplayGraph(t *testing.T, e *Engine, threadID, turnID string, start time.Time, first *time.Duration) store.GraphView {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		view, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true, Limit: -1})
		if err != nil {
			t.Fatal(err)
		}
		if *first == 0 && len(view.Links) > 0 {
			*first = time.Since(start)
		}
		turn, err := e.store.GetTurn(turnID)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Status != store.TurnRunning {
			if turn.Status != store.TurnDone {
				t.Fatalf("replay failed: %s", turn.Error)
			}
			final, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true, Limit: -1})
			if err != nil {
				t.Fatal(err)
			}
			if *first == 0 && len(final.Links) > 0 {
				*first = time.Since(start)
			}
			return final
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("graph replay never settled")
	return store.GraphView{}
}
