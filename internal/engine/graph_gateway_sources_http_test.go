package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Gateway-hosted tools stay on builtin_tool receipts. When a completed receipt
// carries a citable result body, read_graph sources must expose it so the first
// update_graph can commit grounded subjects without fabricating local tools.
func TestGatewayHostedToolResultsAppearInGraphSourcesAndCommit(t *testing.T) {
	const (
		tool   = "inventory_lookup"
		result = "Example Org maintains example-service."
		quote  = "Example Org maintains example-service"
	)
	type sourceChoice struct {
		Ref     int64  `json:"ref"`
		Tool    string `json:"tool"`
		CallSeq int64  `json:"call_seq"`
	}
	var (
		e      *Engine
		thread *store.Thread
	)
	var requests *scheduleCompletionHTTP
	e, requests = newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			turnID, err := e.Store().LatestTurnID(thread.ID)
			if err != nil || turnID == "" {
				t.Fatalf("live turn unavailable for gateway receipts: %v", err)
			}
			for _, body := range []string{
				`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"started"}`,
				`{"type":"aigateway.tool","request_id":"req","id":"bare","tool_name":"inventory_lookup","status":"started"}`,
				`{"type":"aigateway.tool","request_id":"req","id":"bare","tool_name":"inventory_lookup","status":"completed"}`,
				fmt.Sprintf(`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":%q,"status":"completed","result":%q}`, tool, result),
			} {
				e.record(store.Event{ThreadID: thread.ID, TurnID: turnID, AgentID: swarm.DefaultManagerID, Kind: KindBuiltinTool, Text: body})
			}
			panelAdmissionCall(w, request, "select-sources", ToolReadGraph, `{"sources":true}`)
		case 2:
			receipt := scriptedToolReceipt(request, "select-sources")
			var menu struct {
				Sources []sourceChoice `json:"sources"`
			}
			if err := json.Unmarshal([]byte(receipt), &menu); err != nil || len(menu.Sources) != 1 ||
				menu.Sources[0].Tool != tool || menu.Sources[0].CallSeq <= 0 || menu.Sources[0].Ref <= menu.Sources[0].CallSeq ||
				strings.Contains(receipt, result) || strings.Contains(receipt, `"id":"lookup"`) ||
				strings.Contains(receipt, "request_id") {
				t.Errorf("source selection should expose the gateway receipt without its body: %s err=%v", receipt, err)
				writeContextFlowReply(w, request.Stream, map[string]any{"content": "Graph fixture could not select evidence."}, "stop")
				return
			}
			args := fmt.Sprintf(`{"links":[{"from":"org","to":"svc","rel":"maintains","citations":[{"source_ref":%d,"quote":%q}]}],"subjects":[{"ref":"org","kind":"company","attrs":{"name":"Example Org"},"status":"confirmed","citations":[{"source_ref":%d,"quote":%q}]},{"ref":"svc","kind":"other","attrs":{"name":"example-service"},"citations":[{"source_ref":%d,"quote":"example-service"}]}]}`,
				menu.Sources[0].Ref, quote, menu.Sources[0].Ref, quote, menu.Sources[0].Ref)
			panelAdmissionCall(w, request, "first-graph-write", ToolUpdateGraph, args)
		case 3:
			receipt := scriptedToolReceipt(request, "first-graph-write")
			if !strings.Contains(receipt, `"ok":true`) || !strings.Contains(receipt, `"revision":1`) {
				t.Errorf("the first graph write did not commit from gateway evidence: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		default:
			t.Errorf("unexpected model request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Unexpected request."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	var err error
	thread, err = e.CreateThread("Gateway graph evidence", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Record the hosted inventory relationship.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != "Recorded." || len(requests.snapshot()) != 3 {
		t.Fatalf("status=%s final=%q requests=%d err=%s", got.Status, got.Final, len(requests.snapshot()), got.Error)
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || view.Revision != 1 || len(view.Subjects) != 2 || len(view.Links) != 1 {
		t.Fatalf("expected grounded graph from gateway evidence: %+v err=%v", view, err)
	}
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var completedWithBody bool
	for _, ev := range events {
		switch ev.Kind {
		case KindBuiltinTool:
			var receipt provider.GatewayToolLifecycle
			if err := json.Unmarshal([]byte(ev.Text), &receipt); err != nil {
				t.Fatalf("builtin receipt: %v", err)
			}
			if receipt.Status == "completed" && receipt.CallID == "lookup" {
				completedWithBody = receipt.Result == result
			}
		case swarm.NotifyToolCall.String(), swarm.NotifyToolResult.String():
			if ev.ToolCallID == "lookup" || strings.Contains(ev.Text, "inventory_lookup(") {
				t.Fatalf("fabricated local tool traffic for gateway work: %+v", ev)
			}
		}
	}
	if !completedWithBody {
		t.Fatal("missing completed gateway receipt with citable body")
	}
}
