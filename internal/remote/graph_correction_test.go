package remote

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneCorrectionBindsTaskVersionAndSourceOverPairlink(t *testing.T) {
	e := testEngine(t)
	if err := e.Config().Update(func(cfg *config.Config) error {
		cfg.Swarm.Graph = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	task, err := e.CreateThread("Inventory", "", "")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := e.CreateThread("Other inventory", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: task.ID, Status: store.TurnDone}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	const quote = "保存在样本箱"
	const prefix = "记录："
	message := &store.Event{ThreadID: task.ID, TurnID: turn.ID, Kind: engine.KindUser, Text: prefix + quote}
	clipped := &store.Event{ThreadID: task.ID, TurnID: turn.ID, Kind: "agent_message", Text: strings.Repeat("长", 450)}
	if err := e.Store().AppendEventsAtomic([]*store.Event{message, clipped}); err != nil {
		t.Fatal(err)
	}

	relay := newFollowupRelay(t, e)
	meta := relay.rpc(t, Request{ID: "meta", Op: OpMeta})
	if !meta.OK || !meta.GraphCorrectionAvailable || meta.DataGeneration == nil {
		t.Fatalf("correction capability absent: %+v", meta)
	}
	for _, compact := range []bool{false, true} {
		history := relay.rpc(t, Request{ID: fmt.Sprintf("history-%v", compact), Op: OpLog, ThreadID: task.ID,
			Before: clipped.Seq + 1, CompactHistory: compact})
		if !history.OK || len(history.Events) != 2 ||
			history.Events[0].Seq != message.Seq || !history.Events[0].GraphSource || history.Events[0].Text != message.Text ||
			history.Events[1].Seq != clipped.Seq || history.Events[1].GraphSource || history.Events[1].Text == clipped.Text {
			t.Fatalf("history did not distinguish original and clipped messages (compact=%v): ok=%v events=%+v", compact, history.OK, history.Events)
		}
	}

	start, end := len(prefix), len(message.Text)
	source := &graph.CorrectionSource{TurnID: turn.ID, Seq: message.Seq, Quote: quote,
		StartByte: &start, EndByte: &end, EventSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(message.Text)))}
	add := graph.Correction{RequestID: "record-original", Action: graph.CorrectionAdd, Rel: "stored_in",
		From:   &graph.CorrectionEndpoint{Kind: "other", Attrs: map[string]any{"name": "Sample"}},
		To:     &graph.CorrectionEndpoint{Kind: "other", Attrs: map[string]any{"name": "Cabinet"}},
		Source: source,
	}
	base := Request{Op: OpGraphCorrect, ThreadID: task.ID, GraphOwner: task.ID, DataGeneration: meta.DataGeneration, GraphCorrection: &add}
	check := func(id string, req Request, code string) Response {
		t.Helper()
		req.ID = id
		got := relay.rpc(t, req)
		if got.OK != (code == "") || got.Code != code {
			t.Fatalf("%s: want %q, got %+v", id, code, got)
		}
		return got
	}
	e.BeginRestore()
	check("restoring", base, "restoring")
	e.FinishRestore()
	if err := e.Config().Update(func(cfg *config.Config) error {
		cfg.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check("graph-disabled", base, "graph_disabled")
	if disabled := relay.rpc(t, Request{ID: "disabled-meta", Op: OpMeta}); disabled.GraphCorrectionAvailable {
		t.Fatal("phone still offers correction while graph is disabled")
	}
	if err := e.Config().Update(func(cfg *config.Config) error {
		cfg.Swarm.Graph = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	noGeneration := base
	noGeneration.DataGeneration = nil
	check("unbound", noGeneration, "bad_request")
	wrongProject := base
	wrongProject.ProjectID = "project"
	check("project", wrongProject, "bad_request")
	wrongOwner := base
	wrongOwner.GraphOwner = foreign.ID
	check("other-owner", wrongOwner, "bad_request")
	staleGeneration := *meta.DataGeneration + 1
	stale := base
	stale.DataGeneration = &staleGeneration
	check("old-data-directory", stale, "graph_conflict")
	otherTask := base
	otherTask.ThreadID, otherTask.GraphOwner = foreign.ID, foreign.ID
	check("foreign-message", otherTask, "graph_invalid")

	saved := check("save", base, "")
	if saved.ThreadID != task.ID || saved.DataGeneration == nil || *saved.DataGeneration != *meta.DataGeneration ||
		saved.GraphCorrection == nil || saved.GraphCorrection.Revision != 1 || saved.GraphCorrection.LinkVersion != 1 {
		t.Fatalf("correction reply lost the task or revision: %+v", saved)
	}
	first := *saved.GraphCorrection
	if retry := check("retry", base, ""); retry.GraphCorrection == nil || !retry.GraphCorrection.Replayed || retry.GraphCorrection.LinkID != first.LinkID {
		t.Fatalf("same request was not idempotent: %+v", retry)
	}
	read := func(id string) GraphReply {
		t.Helper()
		reply := check(id, Request{Op: OpGraph, ThreadID: task.ID}, "")
		if reply.Graph == nil || reply.Graph.Owner != task.ID {
			t.Fatalf("correction graph unavailable: %+v", reply)
		}
		return *reply.Graph
	}
	recorded := read("read-original")
	if len(recorded.Links) != 1 || recorded.Links[0].ID != first.LinkID || !recorded.Links[0].HumanRecorded ||
		len(recorded.Links[0].Evidence) != 1 || recorded.Links[0].Evidence[0].Seq != message.Seq ||
		recorded.Links[0].Evidence[0].Span == nil || recorded.Links[0].Evidence[0].Span.Start != start || recorded.Links[0].Evidence[0].Span.End != end {
		t.Fatalf("phone read lost bounded human evidence: %+v", recorded.Links)
	}

	edit := graph.Correction{RequestID: "edit", Action: graph.CorrectionEdit, LinkID: first.LinkID, LinkVersion: first.LinkVersion, Detail: "Top shelf"}
	req := base
	req.GraphCorrection = &edit
	edited := check("edit", req, "")
	if edited.GraphCorrection == nil || edited.GraphCorrection.LinkVersion != first.LinkVersion+1 {
		t.Fatalf("link version did not advance: %+v", edited)
	}
	withdraw := graph.Correction{RequestID: "withdraw", Action: graph.CorrectionWithdraw,
		LinkID: first.LinkID, LinkVersion: first.LinkVersion, Reason: "Inventory changed"}
	req.GraphCorrection = &withdraw
	check("stale-link", req, "graph_conflict")
	withdraw.LinkVersion = edited.GraphCorrection.LinkVersion
	withdrawn := check("withdraw", req, "")
	if withdrawn.GraphCorrection == nil {
		t.Fatalf("missing withdrawal receipt: %+v", withdrawn)
	}
	undo := graph.Correction{RequestID: "undo", Action: graph.CorrectionUndo, UndoRevision: withdrawn.GraphCorrection.Revision}
	req.GraphCorrection = &undo
	check("undo", req, "")
	restored := read("read-after-undo")
	if len(restored.Links) != 1 || restored.Links[0].ID != first.LinkID || restored.Links[0].Status != graph.LinkCurrent ||
		restored.Revision != withdrawn.GraphCorrection.Revision+1 {
		t.Fatalf("phone could not read corrected link after undo: %+v", restored)
	}
	if e.ActiveWork() != 0 {
		t.Fatal("manual correction launched model work")
	}
}

func TestPhoneGraphSourceNeverLabelsClippedOrSyntheticMessages(t *testing.T) {
	row := store.Event{ThreadID: "task", TurnID: "turn", Seq: 1, Kind: "agent_message", Text: "original"}
	for name, change := range map[string]func(*store.Event){
		"transient":      func(row *store.Event) { row.Seq = 0 },
		"reasoning":      func(row *store.Event) { row.Kind = "reasoning" },
		"other tasks":    func(row *store.Event) { row.SourceThreadID = "other" },
		"replay caption": func(row *store.Event) { row.WorkRecordPayload = true },
		"failed":         func(row *store.Event) { row.Err = "failed" },
		"malformed UTF8": func(row *store.Event) { row.Text = string([]byte{0xff}) },
	} {
		t.Run(name, func(t *testing.T) {
			input := row
			change(&input)
			if eventView(input, config.RemoteConfig{}).GraphSource {
				t.Fatal("non-original event was advertised as editable evidence")
			}
		})
	}
	row.Text = strings.Repeat("<", plaintextBudget())
	cfg := config.RemoteConfig{EventChars: plaintextBudget()}
	if !eventView(row, cfg).GraphSource {
		t.Fatal("test did not reach the second clip boundary")
	}
	if historyEventView(row, cfg).GraphSource {
		t.Fatal("history advertised a clipped event as original")
	}
	body, ok := encodeEventPush("relay", "session", row.ThreadID, row, cfg)
	if !ok || strings.Contains(string(body), `"graph_source"`) {
		t.Fatal("wire clipping left an incorrect source flag")
	}
}
