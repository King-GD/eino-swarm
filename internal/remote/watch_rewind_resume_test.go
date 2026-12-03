package remote

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneWatchResumeReachesARewindOutsideItsLiveEdge(t *testing.T) {
	for _, clipped := range []bool{false, true} {
		t.Run(strconv.FormatBool(clipped), func(t *testing.T) {
			e := testEngine(t)
			thread, err := e.CreateThread("Resume historical conversation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := func() store.Turn {
				t.Helper()
				row := store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
				if err := e.Store().CreateTurn(&row); err != nil {
					t.Fatal(err)
				}
				return row
			}
			appendRow := func(id, kind, text string) int64 {
				t.Helper()
				row := store.Event{ThreadID: thread.ID, TurnID: id, Kind: kind, AgentID: "manager", Text: text}
				if err := e.Store().AppendEvent(&row); err != nil {
					t.Fatal(err)
				}
				return row.Seq
			}
			prior, removed, later := turn(), turn(), turn()
			keptSeq := appendRow(prior.ID, engine.KindUser, "Retained input")
			appendRow(removed.ID, "reasoning", "Preparation belonging to the replaced turn")
			from := appendRow(removed.ID, engine.KindUser, "Original input")
			oldTail := appendRow(later.ID, engine.KindUser, "Later input to be removed")
			relay := newFollowupRelay(t, e)
			first := relay.rpc(t, Request{ID: "first", Op: OpWatch, ThreadID: thread.ID, IncludeDetail: true})
			if !first.OK || first.Seq != oldTail || first.Detail == nil || len(first.Detail.Turns) != 3 || first.Detail.Turns[2].Seq != later.Seq {
				t.Fatalf("phone did not see the original input before disconnecting: %+v", first)
			}
			if reply := relay.rpc(t, Request{ID: "disconnect", Op: OpUnwatch}); !reply.OK {
				t.Fatalf("stop original watch: %+v", reply)
			}
			marker, _, err := e.Store().TruncateFromEventSeq(thread.ID, from)
			if err != nil {
				t.Fatal(err)
			}
			newTurn := turn()
			appendRow(newTurn.ID, engine.KindUser, "Replacement input")
			count := config.DefaultRemoteWatchOpen + 1
			if clipped {
				count += plaintextBudget() / 400
			}
			var ending int64
			for range count {
				ending = appendRow(newTurn.ID, "agent_message", strings.Repeat("é", 300))
			}
			latest := relay.rpc(t, Request{ID: "latest", Op: OpWatch, ThreadID: thread.ID, IncludeDetail: true})
			if !latest.OK || latest.Seq != ending || slices.ContainsFunc(latest.Events, func(row EventView) bool { return row.Seq == marker.Seq }) {
				t.Fatal("bounded latest watch should succeed without reaching the old rewind")
			}
			resume := relay.rpc(t, Request{ID: "resume", Op: OpWatch, ThreadID: thread.ID, IncludeDetail: true, Since: first.Seq})
			if !resume.OK || resume.Seq != ending || resume.More != clipped {
				t.Fatalf("replay watermark %d, more %v, status %v (%s)", resume.Seq, resume.More, resume.OK, resume.Error)
			}
			if !clipped {
				if len(resume.Events) == 0 || resume.Events[0].Seq != marker.Seq || resume.Events[0].Text != strconv.FormatInt(from, 10) ||
					!slices.Equal(resume.Events[0].RewindTurns, []string{removed.ID}) ||
					resume.Events[0].RewindFromTurn != removed.ID || resume.Events[0].RewindFromTurnSeq != removed.Seq ||
					resume.Events[0].RewindThroughTurnSeq != later.Seq || newTurn.Seq <= later.Seq {
					t.Fatal("the previous cursor must reach the stored cut and its removed turn owner")
				}
				return
			}
			// A clipped reply is not allowed to look like complete catch-up. A
			// fresh tail still permits paging the retained conversation on disk.
			if slices.ContainsFunc(resume.Events, func(row EventView) bool { return row.Seq == marker.Seq }) {
				t.Fatal("fixture did not clip the critical rewind marker")
			}
			if page := relay.rpc(t, Request{ID: "earlier", Op: OpLog, ThreadID: thread.ID, Before: marker.Seq}); !page.OK ||
				len(page.Events) != 1 || page.Events[0].Seq != keptSeq {
				t.Fatalf("earlier page must retain the original prefix after the cut: %+v", page)
			}
		})
	}
}
