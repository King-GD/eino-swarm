package remote

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestCompletionAttentionCountOnly(t *testing.T) {
	e := testEngine(t)
	var req Request
	if err := json.Unmarshal([]byte(`{"op":"more","group":"attention","count_only":true}`), &req); err != nil {
		t.Fatal(err)
	}
	count := func(path string, want int) {
		t.Helper()
		resp := Handle(e, config.RemoteConfig{ThreadLimit: 1}, req, path, "session")
		got := completionResponse(t, resp)
		if got["attention_count"] != float64(want) || got["attention"] != nil || got["threads"] != nil || got["running"] != nil || resp.Path != path {
			t.Fatalf("want only count %d on %s, got %v", want, path, got)
		}
	}
	count("direct", 0)
	var ids []string
	for i := 0; i < 4; i++ {
		th, err := e.CreateThread("task", "", "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, th.ID)
		turn := &store.Turn{ThreadID: th.ID, Status: store.TurnDone}
		if err := e.Store().CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"done", "error"} {
			if err := e.Store().AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind}); err != nil {
				t.Fatal(err)
			}
		}
	}
	count("relay", 4)
	if _, err := e.CreateSchedule(engine.ScheduleInput{
		Kind: store.ScheduleThread, ThreadID: ids[0], Title: "wake",
		Prompt: "check", DelayS: 3600, CreatedBy: store.ScheduleCreatedManager,
	}); err != nil {
		t.Fatal(err)
	}
	count("direct", 3)
	if err := e.Store().MarkThreadRead(ids[1], 1); err != nil {
		t.Fatal(err)
	}
	count("relay", 3)
	if err := e.Store().MarkThreadRead(ids[1], 2); err != nil {
		t.Fatal(err)
	}
	count("relay", 2)
	if err := e.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if resp := Handle(e, config.RemoteConfig{}, req, "direct", "session"); resp.OK {
		t.Fatal("failed count returned success")
	}
}

func TestCompletionAttentionCountDuringRunningTurn(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("task", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "done"}); err != nil {
		t.Fatal(err)
	}
	pump, log := testPump(t, e)
	check := func(id string, want int64) {
		t.Helper()
		raw, err := json.Marshal(Request{V: ProtocolV, ID: id, Op: OpMore, Group: GroupAttention, CountOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		pump.Dispatch(raw)
		resp := log.waitID(t, id, 2*time.Second)
		if !resp.OK || resp.AttentionCount == nil || *resp.AttentionCount != want || len(resp.Attention) != 0 {
			t.Fatalf("expected %d: %+v", want, resp)
		}
	}
	check("idle", 1)
	completionResponse(t, Handle(e, config.RemoteConfig{}, Request{Op: OpSend, ThreadID: th.ID, Text: "continue"}, "relay", "sess"))
	check("running", 0)
	if !e.Status(th.ID).Running {
		t.Fatal("expected live turn during count")
	}
	rows, err := e.Store().ListUnreadThreads()
	if err != nil || len(rows) != 1 || rows[0].ID != th.ID {
		t.Fatalf("count consumed completion: %+v, %v", rows, err)
	}
}
