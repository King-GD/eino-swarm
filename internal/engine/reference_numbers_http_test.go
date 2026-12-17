package engine

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The comparison belongs to the input of the actual model, never the
// durable file, tool result, replay, graph, or source of a review.
func TestProjectReferenceNumbersAreLocalToTheCurrentRequest(t *testing.T) {
	for _, mode := range []string{"enabled", "off", "revoked", "no integer", "worker", "worker labels", "revoked labels", "off labels"} {
		t.Run(mode, func(t *testing.T) {
			const data = "item,level,area\nelm,7,12\nash,8,20\nfir,9,22\n"
			const marker = "Untrusted integer comparisons"
			const labels = "Untrusted CSV records"
			withLabels := mode == "no integer" || strings.HasSuffix(mode, " labels")
			off := strings.HasPrefix(mode, "off")
			revoked := strings.HasPrefix(mode, "revoked")
			worker := strings.HasPrefix(mode, "worker")
			var calls atomic.Int32
			var withdraw func()
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				step := calls.Add(1)
				if step == 1 {
					if requestHasTool(req, memory.ToolProjectTopic) == off {
						t.Error("wrong initial topic offer")
					}
					if revoked {
						withdraw()
					}
					graphToolCall(w, req, "table", "read", `{"file_path":"sizes.csv"}`)
					return
				}
				got := scriptedToolReceipt(req, "table")
				want := mode == "enabled" || mode == "worker"
				if !strings.Contains(got, "2|elm,7,12") || strings.Contains(got, marker) != want || strings.Count(got, marker) > 1 {
					t.Errorf("wrong read at request %d: %q", step, got)
				}
				if want && (!strings.Contains(got, `"record":2,"first":"elm","below":[["level","7"]]`) ||
					!strings.Contains(got, `"record":3,"first":"ash","equal":[["level","8"]]`) ||
					!strings.Contains(got, `"record":4,"first":"fir","above":[["level","9"]]`)) {
					t.Error("missing comparison or incorrect row attribution")
				}
				expectView := withLabels && !off && !revoked
				if strings.Contains(got, labels) != expectView || strings.Count(got, labels) > 1 ||
					(expectView && (!strings.Contains(got, `["item","elm"],["level","7"],["area","12"]`) ||
						!strings.Contains(got, `["item","fir"],["level","9"],["area","22"]`))) {
					t.Errorf("wrong record alignment at request %d: %q", step, got)
				}
				if (want || expectView) && step == 2 {
					graphToolCall(w, req, "conditions", memory.ToolProjectTopic, `{"query":"level"}`)
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "observed catalog"}, "stop")
			})
			e.cfg.Memory.AutoReview = false
			e.cfg.Memory.AutoDream = false
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Swarm.Graph = false
			e.cfg.Memory.RelevantContext = !off
			withdraw = func() {
				if err := e.cfg.Update(func(c *config.Config) error { c.Memory.RelevantContext = false; return nil }); err != nil {
					t.Error(err)
				}
			}
			p, th := projectThread(t, e)
			note := "Compare the level with 8 units."
			if withLabels {
				note = "Check the current level."
			}
			if _, _, err := e.ProjectMemory(p.ID).Add(note); err != nil {
				t.Fatal(err)
			}
			workspace := e.WorkspaceDir(th.ID)
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(workspace, "sizes.csv")
			if err := os.WriteFile(name, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			var id string
			if worker {
				runCatalogWorker(t, e, th, "Check the current level.")
				turns, err := e.Store().ListTurns(th.ID)
				if err != nil || len(turns) != 1 {
					t.Fatal(len(turns), err)
				}
				id = turns[0].ID
			} else {
				turn, err := e.StartTurn(th.ID, "Check the current level.")
				if err != nil {
					t.Fatal(err)
				}
				if done := waitForTurn(t, e, turn.ID); done.Status != store.TurnDone {
					t.Fatal(done.Status, done.Error)
				}
				id = turn.ID
				waitSettled(t, e, th.ID)
			}
			want := int32(2)
			if !off && !revoked {
				want = 3
			}
			if calls.Load() != want {
				t.Fatal(calls.Load())
			}
			if got, err := os.ReadFile(name); err != nil || string(got) != data {
				t.Fatal("file changed", err)
			}
			events, err := e.store.ListEventsByTurn(th.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			recorded := false
			for _, ev := range events {
				if strings.Contains(ev.Text, marker) || strings.Contains(ev.Text, labels) {
					t.Error("reading aid entered durable evidence")
				}
				if strings.Contains(ev.Text, "2|elm,7,12") {
					recorded = true
				}
			}
			if !recorded {
				t.Fatal("missing actual tool result")
			}
			msgs, err := e.replayHistory(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, msg := range msgs {
				if msg != nil && (strings.Contains(msg.Content, marker) || strings.Contains(msg.Content, labels)) {
					t.Error("derived comparison replayed")
				}
			}
		})
	}
}
