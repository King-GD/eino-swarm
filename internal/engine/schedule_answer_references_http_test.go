package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// A classifier can mix literal evidence and references even without an index.
// Recover that answer from exact source ranges without repeating the tool or
// treating a well-formed reference as proof of the proposed schedule.
func TestScheduleAnswerSourceReferencesRetryThePendingFinalWithoutReplayingTools(t *testing.T) {
	const (
		callID       = "source-reference-wake"
		armedEvery   = 3600
		external     = "外部归档服务每 45 秒检查一次。"
		localScope   = "**本会话**已安排定时检查。"
		corrected    = "检查完成。外部归档服务的运行频率已记录。"
		claimSpacing = "  \t"
	)
	type draft struct {
		scheduleID, nextRunAt, cadence, body string
	}
	for _, tc := range []struct {
		name           string
		claimedEvery   int
		wantManagers   int32
		wantChecks     int32
		wantCandidates int
	}{
		{name: "matching receipt", claimedEvery: armedEvery, wantManagers: 2, wantChecks: 2, wantCandidates: 1},
		{name: "different cadence", claimedEvery: 7200, wantManagers: 3, wantChecks: 3, wantCandidates: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle, e.cfg.Memory.AutoReview = false, false
			e.cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
			now := time.Now().UTC().Truncate(time.Second)
			e.now = func() time.Time { return now }
			th, err := e.CreateThread("Inspect the archive service", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var managers, checks atomic.Int32
			var original atomic.Pointer[draft]
			var originalID atomic.Value
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				refuse := func(reason string) {
					t.Error(reason)
					http.Error(w, reason, http.StatusBadRequest)
				}
				var req scheduleCompletionRequest
				if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 ||
					req.Messages[0] == nil || req.Messages[0].Role != schema.System {
					refuse("invalid schedule-reference fixture request")
					return
				}
				system := req.Messages[0].Content
				if strings.HasPrefix(system, "## Thread wake authorization classification") {
					writeContextFlowReply(w, false, map[string]any{"content": `{"decision":"unchanged","quote":""}`}, "stop")
					return
				}
				if system != scheduleAnswerPrompt {
					if !req.Stream || !strings.Contains(system, "## Waiting") {
						refuse("unexpected manager protocol")
						return
					}
					switch managers.Add(1) {
					case 1:
						if !requestHasTool(req, ToolScheduleWake) {
							refuse("the manager was not offered the real scheduling tool")
							return
						}
						scriptedToolReply(w, req, callID, ToolScheduleWake, `{"title":"Archive inspection","prompt":"Inspect the archive.","every_s":3600}`)
					case 2:
						var receipt struct {
							OK   bool   `json:"ok"`
							ID   string `json:"id"`
							Next string `json:"next_run_at"`
						}
						if json.Unmarshal([]byte(scriptedToolReceipt(req, callID)), &receipt) != nil || !receipt.OK || receipt.ID == "" || receipt.Next == "" {
							refuse("the manager did not receive a successful wake receipt")
							return
						}
						cadence := fmt.Sprintf("计划 `%s` 每 %d 秒运行一次。", receipt.ID, tc.claimedEvery)
						body := external + "\n" + localScope + claimSpacing + cadence
						original.Store(&draft{scheduleID: receipt.ID, nextRunAt: receipt.Next, cadence: cadence, body: body})
						writeContextFlowReply(w, true, map[string]any{"content": body}, "stop")
					case 3:
						if tc.claimedEvery == armedEvery || checks.Load() != 2 {
							refuse("the manager ran before the referenced draft had a definitive mismatch")
							return
						}
						cue := req.Messages[len(req.Messages)-1].Content
						if !strings.Contains(cue, `"mismatched":["every_s"]`) || strings.Contains(cue, original.Load().body) {
							refuse("the correction lost the persisted cadence diagnosis or leaked the private draft")
							return
						}
						writeContextFlowReply(w, true, map[string]any{"content": corrected}, "stop")
					default:
						refuse("the manager repeated work")
					}
					return
				}

				var body struct {
					Messages      []string `json:"messages"`
					Now           string   `json:"now"`
					QuoteProtocol string   `json:"quote_protocol"`
					Sources       []struct {
						ID      int    `json:"id"`
						Message int    `json:"message"`
						Text    string `json:"text"`
					} `json:"sources"`
				}
				if req.Stream || req.ToolChoice != "none" || len(req.Tools) != 0 || len(req.Messages) != 2 ||
					req.Messages[1] == nil || req.Messages[1].Role != schema.User ||
					json.Unmarshal([]byte(req.Messages[1].Content), &body) != nil || len(body.Messages) != 1 ||
					body.Now != now.Format(time.RFC3339) {
					refuse("classification changed its tool-free protocol or its input clock")
					return
				}
				attempt := checks.Add(1)
				if attempt == 3 && tc.claimedEvery != armedEvery && body.Messages[0] == corrected &&
					body.Sources == nil && body.QuoteProtocol == scheduleAnswerLiteralQuoteProtocol {
					writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
					return
				}
				originalDraft := original.Load()
				if attempt > 2 || originalDraft == nil || body.Messages[0] != originalDraft.body {
					refuse("retry did not classify the original draft")
					return
				}
				turns, err := e.store.ListTurns(th.ID)
				if err != nil || len(turns) != 1 {
					refuse("the policy request did not belong to the original turn")
					return
				}
				pending, err := e.store.ListPendingScheduleAnswers(turns[0].ID)
				if err != nil || len(pending) != 1 || pending[0].State != "pending" ||
					pending[0].Attempts != int(attempt)-1 || pending[0].ClassificationInvalids != int(attempt)-1 {
					refuse("the retry did not retain the pending candidate and its durable format budget")
					return
				}
				claim := map[string]any{"stance": "affirmed", "temporal": "current", "attribution": "assistant",
					"scope": "thread", "new": true, "schedule_id": originalDraft.scheduleID, "every_s": tc.claimedEvery}
				if attempt == 1 {
					if body.Sources != nil || body.QuoteProtocol != scheduleAnswerLiteralQuoteProtocol ||
						strings.Contains(system, "quote_ref") || strings.Contains(body.QuoteProtocol, "quote_ref") {
						refuse("the first classification did not specify literal evidence exclusively")
						return
					}
					originalID.Store(pending[0].ID)
					claim["quote"], claim["scope_quote"] = localScope+claimSpacing+originalDraft.cadence, localScope
					claim["quote_ref"] = []string{"message:1", "message:1"}
				} else {
					if body.QuoteProtocol != scheduleAnswerIndexedQuoteProtocol || strings.Contains(system, "scope_quote") ||
						strings.Contains(body.QuoteProtocol, "scope_quote") {
						refuse("the indexed retry did not specify source references exclusively")
						return
					}
					published, err := e.store.ListTurnEvents(turns[0].ID)
					if err != nil {
						refuse("could not inspect publication before returning the source references")
						return
					}
					for _, event := range published {
						if event.Kind == swarm.NotifyAgentMessage.String() {
							refuse("the draft was published before the source references were checked")
							return
						}
					}
					var reconstructed strings.Builder
					var first, last int
					for i, source := range body.Sources {
						if source.ID != i+1 || source.Message != 1 || source.Text == "" {
							refuse("the listed sources were not identified in candidate order")
							return
						}
						reconstructed.WriteString(source.Text)
						if strings.Contains(source.Text, localScope) {
							first = source.ID
						}
						if strings.Contains(source.Text, originalDraft.cadence) {
							last = source.ID
						}
					}
					if pending[0].ID != originalID.Load() || reconstructed.String() != originalDraft.body ||
						first <= 1 || last <= first {
						refuse("the retry did not supply the same candidate's exact Chinese Markdown spans")
						return
					}
					claim["quote_ref"], claim["scope_ref"] = []int{first, last}, []int{first, first}
				}
				raw, _ := json.Marshal(map[string]any{"claims": []any{claim}})
				writeContextFlowReply(w, false, map[string]any{"content": string(raw)}, "stop")
			}))
			t.Cleanup(endpoint.Close)
			e.cfg.Models.Providers[0].BaseURL = endpoint.URL
			e.cfg.Models.Providers[0].Model = "offline-source-reference"
			useEngineBackoffClock(t, e)
			sub := e.Subscribe(th.ID)
			defer sub.Close()
			turn, err := e.StartTurn(th.ID, "Inspect the archive and arrange a recurring check.")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = e.Interrupt(th.ID) }()
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)

			originalDraft := original.Load()
			if originalDraft == nil {
				t.Fatal("the manager never produced a draft after executing the tool")
			}
			wantFinal := originalDraft.body
			if tc.claimedEvery != armedEvery {
				wantFinal = corrected
			}
			if got.Status != store.TurnDone || got.Final != wantFinal ||
				managers.Load() != tc.wantManagers || checks.Load() != tc.wantChecks {
				t.Fatalf("same-turn publication failed: turn=%+v manager=%d policy=%d", got, managers.Load(), checks.Load())
			}
			assertFixtureBackoffWaits(t, e, 5*time.Second)
			rows, err := e.store.ListSchedules()
			if err != nil || len(rows) != 1 || rows[0].ID != originalDraft.scheduleID ||
				rows[0].Status != store.ScheduleActive || rows[0].Kind != store.ScheduleThread ||
				rows[0].ArmedTurnID != turn.ID || rows[0].EveryS != armedEvery ||
				rows[0].NextRunAt.Format(time.RFC3339Nano) != originalDraft.nextRunAt {
				t.Fatalf("verification or correction changed the visible schedule: %+v %v", rows, err)
			}
			pending, err := e.store.ListPendingScheduleAnswers(turn.ID)
			if err != nil || len(pending) != tc.wantCandidates || pending[0].ID != originalID.Load() ||
				pending[0].Attempts != 1 || pending[len(pending)-1].State != "accepted" {
				t.Fatalf("terminal result lost its candidate decisions: %+v %v", pending, err)
			}
			if tc.claimedEvery != armedEvery && pending[0].State != "rejected" {
				t.Fatal("the mismatched original candidate was not rejected")
			}
			for _, row := range pending {
				if row.Payload != "" {
					t.Fatal("terminal result retained a private payload")
				}
			}
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			assertScheduleSourceReferenceEvents(t, events, turn.ID, callID, pending[0].ID, wantFinal, originalDraft.cadence)
			var live []store.Event
		drain:
			for {
				select {
				case event := <-sub.C:
					live = append(live, event)
				default:
					break drain
				}
			}
			assertScheduleSourceReferenceEvents(t, live, turn.ID, callID, pending[0].ID, wantFinal, originalDraft.cadence)
			if history := replayDump(t, e, th.ID); strings.Count(history, wantFinal) != 1 ||
				(tc.claimedEvery != armedEvery && strings.Contains(history, originalDraft.cadence)) {
				t.Fatal("replay did not contain exactly the supported answer")
			}
		})
	}
}

func assertScheduleSourceReferenceEvents(t *testing.T, events []store.Event, turnID, callID, candidateID, final, originalCadence string) {
	t.Helper()
	var calls, results, waits, corrections, answers int
	for _, event := range events {
		if event.TurnID != turnID {
			continue
		}
		switch event.Kind {
		case swarm.NotifyToolCall.String():
			if event.ToolCallID == callID {
				calls++
			}
		case swarm.NotifyToolResult.String():
			if event.ToolCallID == callID {
				results++
			}
		case KindModelBackoff:
			var detail struct {
				Code        string `json:"code"`
				Detail      string `json:"detail"`
				CandidateID string `json:"candidate_id"`
				Attempt     int    `json:"attempt"`
			}
			if json.Unmarshal([]byte(event.Text), &detail) != nil || detail.CandidateID != candidateID || detail.Attempt != 1 ||
				strings.Contains(event.Text, originalCadence) {
				t.Fatalf("wrong classification receipt: %s", event.Text)
			}
			if detail.Code == "classification_recovered" {
				continue
			}
			waits++
			if detail.Code != "classification_invalid" || detail.Detail != "claim_shape" {
				t.Fatalf("wrong classification retry receipt: %s", event.Text)
			}
		case KindModelRetry:
			corrections++
			var receipt struct{ Reason, Code string }
			if json.Unmarshal([]byte(event.Text), &receipt) != nil ||
				receipt.Reason != "schedule_claim_unverified" || receipt.Code != "no_matching_schedule" {
				t.Fatalf("the exact reference bypassed the current schedule check: %s", event.Text)
			}
		case swarm.NotifyAgentMessage.String():
			answers++
			if event.Text != final {
				t.Fatalf("unapproved manager prose became visible: %s", event.Text)
			}
		}
		if strings.Contains(event.Text, `"quote_ref"`) || strings.Contains(event.Text, `"scope_ref"`) ||
			(!strings.Contains(final, originalCadence) && strings.Contains(event.Text, originalCadence)) {
			t.Fatalf("private source references or rejected prose became visible: %s", event.Text)
		}
	}
	wantCorrections := 0
	if !strings.Contains(final, originalCadence) {
		wantCorrections = 1
	}
	if calls != 1 || results != 1 || waits != 1 || corrections != wantCorrections || answers != 1 {
		t.Fatalf("public evidence calls=%d results=%d waits=%d corrections=%d answers=%d", calls, results, waits, corrections, answers)
	}
}
