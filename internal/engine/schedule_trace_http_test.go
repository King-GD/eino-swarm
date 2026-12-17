package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestScheduledTraceRetainsModelFinishEvidence(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		w.Header().Set("X-Request-ID", id)
		if step == 1 {
			writeScheduleCompletionTool(w, request, ToolReportSchedule, `{"findings":""}`)
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
	})
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
		t.Fatalf("scheduled trace failed: %+v", got)
	}
	trace, err := e.Store().ReadTurnTrace(context.Background(), turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for _, c := range trace.Calls {
		if !isManagerAgent(c.AgentID) {
			continue
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		finish, signal := "stop", "none"
		if n == 0 {
			finish, signal = "tool_calls", "decoded"
		}
		if fields["finish_reason"] != finish || fields["tool_call_signal"] != signal || fields["request_id"] != id {
			t.Errorf("call %d: missing or wrong terminal evidence: %s", n, b)
		}
		n++
	}
	if n != 2 {
		t.Fatalf("manager calls = %d", n)
	}
}
