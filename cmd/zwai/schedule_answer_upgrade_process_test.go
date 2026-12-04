//go:build !windows

package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

const (
	upgradeScheduleOriginal    = "I armed a recurring inspection on this conversation every 90 seconds."
	upgradeScheduleReplacement = "The task inbox was empty when I checked."
	upgradeScheduleThought     = "I checked the inbox and have a result to report."
	upgradeScheduleReasoningID = "deferred-candidate-reasoning"
	upgradeScheduleToolID      = "deferred-inbox-read"
	// Exact scheduleAnswerPrompt used by the bb153596 pause producer.
	upgradeScheduleLegacyPromptSHA256 = "59390cc9e0855c0b29f2958b6703d4174488acd33fd92a8f150b341e58008041"
)

// The historical binary must create its own private candidate, human pause
// and handoff checkpoints. Its last assistant message carries both the
// visible reasoning and the raw Responses state that exposed the stale ID.
func TestUpgradeDeferredScheduleAnswerPublishesItsFirstReplacement(t *testing.T) {
	oldBinary := os.Getenv("ZWAI_DEFERRED_SCHEDULE_OLD_BINARY")
	newBinary := os.Getenv("ZWAI_DEFERRED_SCHEDULE_NEW_BINARY")
	if oldBinary == "" && newBinary == "" {
		t.Skip("provide the legacy pause producer and replacement via ZWAI_DEFERRED_SCHEDULE_OLD_BINARY and ZWAI_DEFERRED_SCHEDULE_NEW_BINARY")
	}
	if upgradeBinaryHash(t, oldBinary) == upgradeBinaryHash(t, newBinary) {
		t.Fatal("the legacy and replacement engines must be distinct binaries")
	}
	for _, name := range []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL", "ZWAI_MODEL_API_KEY", "ZWAI_MODEL_BASE_URL", "ZWAI_MODEL_NAME"} {
		t.Setenv(name, "")
	}
	fixture := &upgradeScheduleModel{t: t, prompt: scheduleAnswerProcessPrompt(t)}
	server := httptest.NewServer(http.HandlerFunc(fixture.serve))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	cfg, err := config.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Product.Mode = config.ProductModeLocal
	cfg.Models.Default = "offline-schedule-upgrade"
	cfg.Models.Providers = []config.Provider{{
		ID: cfg.Models.Default, BaseURL: server.URL, Model: "offline-schedule-upgrade",
		APIMode: config.APIModeResponses, TimeoutSeconds: 40, ContextWindow: 128000,
	}}
	cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
	cfg.Swarm.AutoTitle, cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false, false
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	old := startRestartProcess(t, dir, oldBinary, "engine", "--data-dir", dataDir, "--addr", "127.0.0.1:0")
	oldRecord := waitRestartRecord(t, dataDir, 0, 15*time.Second, old)
	if oldRecord.PID != old.cmd.Process.Pid {
		t.Fatalf("the historical lease belongs to another process: %+v", oldRecord)
	}
	waitRestartReady(t, oldRecord.URL, 10*time.Second)
	var created struct {
		Thread store.Thread `json:"thread"`
	}
	restartJSON(t, http.MethodPost, oldRecord.URL+"/api/threads", map[string]string{"title": "Schedule answer handoff"}, http.StatusCreated, &created)
	threadPath := "/api/threads/" + created.Thread.ID
	var started struct {
		Turn store.Turn `json:"turn"`
	}
	restartJSON(t, http.MethodPost, oldRecord.URL+threadPath+"/turns", map[string]string{"text": "Inspect the task inbox."}, http.StatusAccepted, &started)
	var live struct {
		Status engine.Status `json:"status"`
	}
	var before restartProcessTrace
	waitRestartCondition(t, 30*time.Second, "the invalid classifier's original Continue pause", func() bool {
		restartJSON(t, http.MethodGet, oldRecord.URL+threadPath, nil, http.StatusOK, &live)
		if !live.Status.Running || !live.Status.AwaitingContinue || live.Status.TurnID != started.Turn.ID {
			return false
		}
		before = restartTrace(t, oldRecord.URL, started.Turn.ID)
		return slices.ContainsFunc(before.Events, func(event store.Event) bool {
			return event.Kind == engine.KindMaxIterations
		})
	})
	if before.Turn.Status != store.TurnRunning || before.Turn.Final != "" || fixture.manager.Load() != 2 || fixture.invalid.Load() != 3 || fixture.approved.Load() != 0 {
		t.Fatalf("the legacy turn did not defer its original answer: turn=%+v manager=%d invalid=%d approvals=%d", before.Turn, fixture.manager.Load(), fixture.invalid.Load(), fixture.approved.Load())
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(cfg.DBPath())+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var oldID, state string
	var invalid int
	if err := db.QueryRowContext(t.Context(), "SELECT id, state, classification_invalids FROM pending_schedule_answers WHERE turn_id = ? AND kind = 'answer'", started.Turn.ID).Scan(&oldID, &state, &invalid); err != nil || oldID == "" || state != "deferred" || invalid != 3 {
		t.Fatalf("the legacy answer did not retain its durable invalid budget: id=%q state=%q invalid=%d error=%v", oldID, state, invalid, err)
	}
	assertUpgradeSchedulePause(t, before.Events, oldID)

	process, replacement := handoffUpgradePrivateEngine(t, dir, dataDir, newBinary, old, oldRecord)
	checkpointSeq := assertUpgradeScheduleCheckpoint(t, db, started.Turn.ID, oldID)
	var after restartProcessTrace
	waitRestartCondition(t, 10*time.Second, "the original turn's replacement answer", func() bool {
		after = restartTrace(t, replacement.URL, started.Turn.ID)
		return after.Turn.Status != store.TurnRunning
	})
	if after.Turn.ID != started.Turn.ID || after.Turn.Status != store.TurnDone || after.Turn.Final != upgradeScheduleReplacement ||
		fixture.manager.Load() != 3 || fixture.invalid.Load() != 3 || fixture.approved.Load() != 1 {
		t.Fatalf("the replacement did not publish its first answer in the same turn: status=%s final=%q error=%q manager=%d invalid=%d approvals=%d",
			after.Turn.Status, after.Turn.Final, after.Turn.Error, fixture.manager.Load(), fixture.invalid.Load(), fixture.approved.Load())
	}
	var resumed, publications, toolCalls int
	for _, event := range after.Events {
		if strings.Contains(event.Text, upgradeScheduleOriginal) || strings.Contains(event.Text, "answer_restore_invalid") {
			t.Fatalf("the public trace contains private or rejected answer text: %+v", event)
		}
		if event.Kind == engine.KindRestartResumed && event.Seq > checkpointSeq {
			resumed++
		}
		if event.Kind == "agent_message" && event.AgentID == "manager" && event.Text == upgradeScheduleReplacement && event.Seq > checkpointSeq {
			publications++
		}
		if event.Kind == "tool_call" && event.ToolCallID == upgradeScheduleToolID {
			toolCalls++
		}
	}
	if resumed != 1 || publications != 1 || toolCalls != 1 {
		t.Fatalf("handoff duplicated or lost original work: resumes=%d publications=%d tool calls=%d", resumed, publications, toolCalls)
	}
	var replacementID string
	if err := db.QueryRowContext(t.Context(), "SELECT id FROM pending_schedule_answers WHERE turn_id = ? AND kind = 'answer' AND state = 'accepted'", started.Turn.ID).Scan(&replacementID); err != nil || replacementID == "" || replacementID == oldID {
		t.Fatalf("terminal state lost the replacement's distinct accepted identity: original=%q replacement=%q error=%v", oldID, replacementID, err)
	}
	stopScheduleAnswerRecoveryProcess(t, process)
	t.Logf("legacy deferral published its first replacement: turn=%s checkpoint=%d original=%s accepted=%s classifier_invalids=%d",
		after.Turn.ID, checkpointSeq, oldID, replacementID, fixture.invalid.Load())
}

type upgradeScheduleModel struct {
	t                          *testing.T
	prompt                     string
	manager, invalid, approved atomic.Int32
}

type upgradeScheduleItem struct {
	Type, Role, ID, Name, Output string
	CallID                       string `json:"call_id"`
	Encrypted                    string `json:"encrypted_content"`
	Content                      []struct{ Type, Text string }
}

func (f *upgradeScheduleModel) serve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input      []upgradeScheduleItem
		Tools      []struct{ Name string }
		ToolChoice string `json:"tool_choice"`
		Stream     bool
	}
	refuse := func(message string) {
		f.t.Error(message)
		http.Error(w, message, http.StatusBadRequest)
	}
	if r.Method != http.MethodPost || r.URL.Path != "/responses" || r.Header.Get("Authorization") != "" ||
		json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Input) < 2 || len(req.Input[0].Content) == 0 || req.Input[0].Role != "system" {
		refuse("expected a keyless Responses request with a system prompt")
		return
	}
	prompt := req.Input[0].Content[0].Text
	legacyPrompt := fmt.Sprintf("%x", sha256.Sum256([]byte(prompt))) == upgradeScheduleLegacyPromptSHA256
	if legacyPrompt || prompt == f.prompt {
		if len(req.Input) != 2 || len(req.Input[0].Content) != 1 || req.Input[0].Content[0].Type != "input_text" ||
			req.Input[1].Role != "user" || len(req.Input[1].Content) != 1 || req.Input[1].Content[0].Type != "input_text" || len(req.Tools) != 0 {
			refuse("the classifier did not send its exact two-message tool-free request")
			return
		}
		input := restartModelInput{
			Messages: []*schema.Message{schema.SystemMessage(prompt), schema.UserMessage(req.Input[1].Content[0].Text)},
			Stream:   req.Stream, ToolChoice: req.ToolChoice,
		}
		switch {
		case legacyPrompt && restartClassificationMatches(input, prompt, upgradeScheduleOriginal) && f.invalid.Add(1) <= 3:
			invalid := `{"claims":[{"quote":%q,"scope":"thread","scope_quote":"absent witness","stance":"affirmed","temporal":"current","attribution":"assistant","new":true,"every_s":90}]}`
			writeUpgradeScheduleResponse(w, false, upgradeScheduleText(fmt.Sprintf(invalid, upgradeScheduleOriginal)))
		case restartClassificationMatches(input, f.prompt, upgradeScheduleReplacement) && f.approved.Add(1) == 1:
			writeUpgradeScheduleResponse(w, false, upgradeScheduleText(`{"claims":[]}`))
		default:
			refuse("the classifier requested an unknown candidate or retried beyond its budget")
		}
		return
	}
	if !req.Stream || !strings.Contains(req.Input[0].Content[0].Text, "## Waiting") {
		refuse("the fixture received an unknown model request")
		return
	}
	switch f.manager.Add(1) {
	case 1:
		if !slices.ContainsFunc(req.Tools, func(tool struct{ Name string }) bool { return tool.Name == "read_task_messages" }) {
			refuse("the original manager did not offer its task inbox tool")
			return
		}
		writeUpgradeScheduleResponse(w, true, map[string]any{
			"type": "function_call", "id": "deferred-tool-item", "call_id": upgradeScheduleToolID,
			"name": "read_task_messages", "arguments": "{}",
		})
	case 2:
		if len(req.Tools) == 0 || !upgradeScheduleHasToolReceipt(req.Input) {
			refuse("the original manager did not receive its real tool result")
			return
		}
		writeUpgradeScheduleResponse(w, true, map[string]any{
			"type": "reasoning", "id": upgradeScheduleReasoningID, "encrypted_content": "opaque-deferred-reasoning",
			"summary": []map[string]string{{"type": "summary_text", "text": upgradeScheduleThought}},
		}, upgradeScheduleText(upgradeScheduleOriginal))
	case 3:
		var retained bool
		for _, item := range req.Input {
			retained = retained || item.Type == "reasoning" && item.ID == upgradeScheduleReasoningID && item.Encrypted == "opaque-deferred-reasoning"
			for _, part := range item.Content {
				if strings.Contains(part.Text, upgradeScheduleOriginal) {
					refuse("the replacement replayed private original prose")
					return
				}
			}
		}
		if f.invalid.Load() != 3 || len(req.Tools) != 0 || !retained || !upgradeScheduleHasToolReceipt(req.Input) {
			refuse("the first rewrite reoffered tools or lost original reasoning or the completed tool receipt")
			return
		}
		writeUpgradeScheduleResponse(w, true, upgradeScheduleText(upgradeScheduleReplacement))
	default:
		refuse("the replacement repeated the manager request")
	}
}

func upgradeScheduleHasToolReceipt(input []upgradeScheduleItem) bool {
	calls, results := 0, 0
	for _, item := range input {
		switch {
		case item.Type == "function_call" && item.CallID == upgradeScheduleToolID && item.Name == "read_task_messages":
			calls++
		case item.Type == "function_call_output" && item.CallID == upgradeScheduleToolID:
			var receipt struct {
				OK       bool
				Messages []json.RawMessage
			}
			if json.Unmarshal([]byte(item.Output), &receipt) == nil && receipt.OK && receipt.Messages != nil && len(receipt.Messages) == 0 {
				results++
			}
		}
	}
	return calls == 1 && results == 1
}

func upgradeScheduleText(text string) map[string]any {
	return map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": text}}}
}

func writeUpgradeScheduleResponse(w http.ResponseWriter, stream bool, items ...map[string]any) {
	response := map[string]any{"id": "offline-schedule-upgrade", "status": "completed", "output": items}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	raw, _ := json.Marshal(map[string]any{"type": "response.completed", "response": response})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
}

func assertUpgradeSchedulePause(t *testing.T, events []store.Event, oldID string) {
	t.Helper()
	var invalid, deferred, pause int
	for _, event := range events {
		var body struct {
			Code, Detail, Reason string
			CandidateID          string                        `json:"candidate_id"`
			LastFailure          struct{ Code, Detail string } `json:"last_failure"`
		}
		if json.Unmarshal([]byte(event.Text), &body) != nil {
			continue
		}
		switch {
		case event.Kind == "model_backoff" && body.CandidateID == oldID && body.Code == "classification_invalid" && body.Detail == "scope_quote":
			invalid++
		case event.Kind == "model_backoff" && body.CandidateID == oldID && body.Code == "classification_deferred" && body.Detail == "invalid" &&
			body.LastFailure.Code == "classification_invalid" && body.LastFailure.Detail == "scope_quote":
			deferred++
		case event.Kind == engine.KindMaxIterations && body.Reason == "classification_deferred":
			pause++
		}
	}
	if invalid != 2 || deferred != 1 || pause != 1 {
		t.Fatalf("the legacy engine missed its distinct invalid deferral pause: invalid=%d deferred=%d pause=%d", invalid, deferred, pause)
	}
}

func assertUpgradeScheduleCheckpoint(t *testing.T, db *sql.DB, turnID, oldID string) int64 {
	t.Helper()
	var seq int64
	var raw string
	if err := db.QueryRowContext(t.Context(), "SELECT seq, text FROM events WHERE turn_id = ? AND kind = ? ORDER BY seq DESC LIMIT 1", turnID, engine.KindRestartCheckpoint).Scan(&seq, &raw); err != nil {
		t.Fatal(err)
	}
	var checkpoint struct {
		Pause       string
		CapReason   string            `json:"cap_reason"`
		CapExtend   int               `json:"cap_extend"`
		CapDecision *bool             `json:"cap_decision"`
		History     []*schema.Message `json:"manager_history"`
	}
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil || checkpoint.Pause != "cap" || checkpoint.CapReason != "classification_deferred" || checkpoint.CapExtend <= 0 || checkpoint.CapDecision != nil {
		t.Fatalf("the real checkpoint lost its pending Continue state: pause=%q reason=%q extend=%d decision=%v error=%v", checkpoint.Pause, checkpoint.CapReason, checkpoint.CapExtend, checkpoint.CapDecision, err)
	}
	for _, message := range checkpoint.History {
		if message != nil && message.Role == schema.Assistant && message.Content == "" &&
			message.ReasoningContent == upgradeScheduleThought && message.Extra["zwai_pending_schedule_answer"] == oldID {
			responses, err := json.Marshal(message.Extra["responses_output"])
			if err == nil && strings.Contains(string(responses), upgradeScheduleReasoningID) && !strings.Contains(string(responses), upgradeScheduleOriginal) {
				return seq
			}
		}
	}
	t.Fatalf("checkpoint %d did not reproduce the older candidate identity alongside reasoning and Responses state", seq)
	return 0
}
