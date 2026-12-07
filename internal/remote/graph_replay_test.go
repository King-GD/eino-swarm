package remote

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestPhoneReplaysAndEnrichesItsTaskGraphOverPairlink(t *testing.T) {
	e := testEngine(t)
	project, err := e.CreateProject("Shared work", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Graph replay", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	graphWrite(t, e.Store(), thread.ID, project.ID, graph.Batch{Subjects: []graph.SubjectInput{
		{Kind: "repo", Attrs: map[string]any{"path": "example/existing"}},
	}})
	relay := newFollowupRelay(t, e)
	if reply := relay.rpc(t, Request{ID: "merge", Op: OpGraphMerge, ThreadID: thread.ID, ProjectID: project.ID}); !reply.OK {
		t.Fatalf("could not seed an independent project graph: %+v", reply)
	}
	if reply := relay.rpc(t, Request{ID: "watch", Op: OpWatch, ThreadID: thread.ID}); !reply.OK || reply.Op != OpReady {
		t.Fatalf("watch did not reach the task: %+v", reply)
	}
	for _, refusal := range []struct {
		request Request
		code    string
	}{
		{Request{ID: "project-replay", Op: OpGraphExtract, ProjectID: project.ID}, "bad_request"},
		{Request{ID: "two-scopes", Op: OpGraphEnrich, ThreadID: thread.ID, ProjectID: project.ID}, "bad_request"},
		{Request{ID: "missing-task", Op: OpGraphEnrich, ThreadID: "missing"}, "not_found"},
		{Request{ID: "unconfirmed-clear", Op: OpGraphExtract, ThreadID: thread.ID, GraphClear: true}, "bad_request"},
		{Request{ID: "project-clear", Op: OpGraphExtract, ThreadID: thread.ID, GraphClear: true, GraphOwner: project.ID}, "graph_conflict"},
		{Request{ID: "semantic-clear", Op: OpGraphEnrich, ThreadID: thread.ID, GraphClear: true, GraphOwner: thread.ID}, "bad_request"},
	} {
		if reply := relay.rpc(t, refusal.request); reply.OK || reply.Code != refusal.code || reply.TurnID != "" {
			t.Fatalf("%s got %+v, want %s without a turn", refusal.request.ID, reply, refusal.code)
		}
	}

	started := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	pause := sync.OnceFunc(func() {
		close(started)
		<-release
	})
	// Hold the actual replay receipt query after the turn owns the runtime.
	// The private callback stays registered until this store closes.
	if err := e.Store().DB().Callback().Row().Before("gorm:row").Register("hold_phone_graph_replay", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "JOIN events r ON") {
			pause()
		}
	}); err != nil {
		t.Fatal(err)
	}

	local := relay.rpc(t, Request{ID: "keep", Op: OpGraphExtract, ThreadID: thread.ID})
	if !local.OK || local.TurnID == "" {
		t.Fatalf("task replay did not start: %+v", local)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("replay never reached the held graph read")
	}
	live := phoneGraphEvent(t, relay, local.TurnID, engine.KindUser)
	if live.Status == nil || !live.Status.Running || live.Status.TurnID != local.TurnID || live.Status.GraphReplayMode != "local" {
		t.Fatalf("live graph caption did not carry its active replay: %+v", live.Status)
	}
	ready := relay.rpc(t, Request{ID: "reopen", Op: OpWatch, ThreadID: thread.ID, IncludeDetail: true})
	if ready.Status == nil || ready.Status.GraphReplayMode != "local" || ready.Detail == nil || ready.Detail.Running == nil || ready.Detail.Running.GraphReplayMode != "local" {
		t.Fatalf("reopening the watch lost the active replay: status=%+v detail=%+v", ready.Status, ready.Detail)
	}
	if reply := relay.rpc(t, Request{ID: "enrich-while-replaying", Op: OpGraphEnrich, ThreadID: thread.ID}); reply.OK || reply.Code != "busy" || reply.TurnID != "" {
		t.Fatalf("semantic enrichment interrupted the local replay: %+v", reply)
	}
	unblock()
	assertGraphReplayDone(t, e, relay, local, "local", false)

	semantic := relay.rpc(t, Request{ID: "semantic", Op: OpGraphEnrich, ThreadID: thread.ID})
	assertGraphReplayDone(t, e, relay, semantic, "semantic", false)
	if reply := relay.rpc(t, Request{ID: "preserved", Op: OpGraph, ThreadID: thread.ID}); !reply.OK || reply.Graph == nil || len(reply.Graph.Subjects) != 1 {
		t.Fatalf("incremental replay or enrichment removed the existing task graph: %+v", reply.Graph)
	}
	clear := relay.rpc(t, Request{ID: "clear", Op: OpGraphExtract, ThreadID: thread.ID, GraphClear: true, GraphOwner: thread.ID})
	assertGraphReplayDone(t, e, relay, clear, "local", true)
	if reply := relay.rpc(t, Request{ID: "cleared-task", Op: OpGraph, ThreadID: thread.ID}); !reply.OK || reply.Graph == nil || len(reply.Graph.Subjects) != 0 {
		t.Fatalf("confirmed rebuild retained the previous task graph: %+v", reply.Graph)
	}
	if reply := relay.rpc(t, Request{ID: "project-after-replay", Op: OpGraph, ProjectID: project.ID}); !reply.OK || reply.Graph == nil || len(reply.Graph.Subjects) != 1 {
		t.Fatalf("task rebuild modified the project graph: %+v", reply.Graph)
	}

	if err := e.Config().Update(func(cfg *config.Config) error {
		cfg.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{OpGraphExtract, OpGraphEnrich} {
		if reply := relay.rpc(t, Request{ID: op, Op: op, ThreadID: thread.ID}); reply.OK || reply.Code != "graph_disabled" {
			t.Fatalf("%s bypassed disabled work records: %+v", op, reply)
		}
	}
}

func phoneGraphEvent(t *testing.T, relay *followupRelay, turnID, kind string) Response {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for i := 0; ; i++ {
		if i == len(relay.seen) {
			relay.receive(t, deadline)
		}
		reply := relay.seen[i]
		if reply.Op == OpEvent && reply.Event != nil && reply.Event.TurnID == turnID {
			if reply.Event.Kind == kind {
				return reply
			}
			if reply.Event.Kind == "error" {
				t.Fatalf("turn %s failed before %s: %+v", turnID, kind, reply.Event)
			}
		}
	}
}

func assertGraphReplayDone(t *testing.T, e *engine.Engine, relay *followupRelay, ack Response, mode string, clear bool) {
	t.Helper()
	if !ack.OK || ack.TurnID == "" {
		t.Fatalf("%s graph operation was refused: %+v", mode, ack)
	}
	done := phoneGraphEvent(t, relay, ack.TurnID, "done")
	if done.Status == nil || done.Status.Running || done.Status.GraphReplayMode != "" {
		t.Fatalf("terminal watch still showed graph work: %+v", done.Status)
	}
	turn, err := e.Store().GetTurn(ack.TurnID)
	if err != nil || turn.Status != store.TurnDone || !turn.GraphReplay || turn.GraphReplayMode != mode || turn.GraphClear != clear {
		t.Fatalf("RPC did not start the expected replay: turn=%+v err=%v", turn, err)
	}
}
