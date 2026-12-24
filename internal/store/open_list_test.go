package store

import (
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestOpeningAConversationSkipsStoredBodies(t *testing.T) {
	s := open(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	prompt := "prompt-" + strings.Repeat("p", 4096)
	result := "result-" + strings.Repeat("r", 4096)
	human := "human-" + strings.Repeat("h", 64)
	protocol := "protocol-" + strings.Repeat("g", 4096)
	answer := "answer-" + strings.Repeat("a", 4096)
	rows := []Event{
		{ThreadID: th.ID, TurnID: "human", Kind: "spawned", AgentID: "worker-1", Role: "worker", Text: prompt},
		{ThreadID: th.ID, TurnID: "human", Kind: "finished", AgentID: "worker-1", Role: "worker", Text: result, Err: "worker failed"},
		{ThreadID: th.ID, TurnID: "human", Kind: "cleanup", AgentID: "manager", Text: "stopped 0"},
		{ThreadID: th.ID, TurnID: "check", Kind: "workers_retained", AgentID: "manager", Text: `{"worker_ids":["worker-1"]}`},
		{ThreadID: th.ID, TurnID: "check", Kind: "error", AgentID: "manager", Text: "visible failure", Err: "stopped"},
	}
	for i := range rows {
		if err := s.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, turn := range []Turn{
		{ID: "human", ThreadID: th.ID, Status: TurnDone, UserText: human, Final: answer, DurationMS: 1200},
		{ID: "goal", ThreadID: th.ID, Status: TurnDone, UserText: protocol, Final: answer, GoalContinue: true, DurationMS: 3400},
		{ID: "schedule", ThreadID: th.ID, Status: TurnError, UserText: protocol, Final: answer, ScheduleContinue: true, Error: "check failed", DurationMS: 900},
	} {
		if err := s.CreateTurn(&turn); err != nil {
			t.Fatal(err)
		}
	}

	var queries []string
	if err := s.db.Callback().Query().After("gorm:query").Register("test:opening_sql", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" || strings.Contains(tx.Statement.Table, "events") {
			queries = append(queries, tx.Statement.SQL.String())
		}
	}); err != nil {
		t.Fatal(err)
	}
	roster, err := s.ListRosterIdentities(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || !strings.Contains(queries[0], "CASE WHEN kind IN ('spawned', 'finished')") {
		t.Fatalf("roster query=%v", queries)
	}
	if len(roster) != 5 {
		t.Fatalf("roster=%+v", roster)
	}
	if roster[0].Kind != "spawned" || roster[0].AgentID != "worker-1" || roster[0].Role != "worker" || roster[0].Text != "" {
		t.Fatalf("spawn identity=%+v", roster[0])
	}
	if roster[1].Kind != "finished" || roster[1].Text != "" || roster[1].Err != "worker failed" {
		t.Fatalf("finish identity=%+v", roster[1])
	}
	if roster[2].Text != "stopped 0" || roster[3].Text != `{"worker_ids":["worker-1"]}` || roster[4].Text != "visible failure" {
		t.Fatalf("small roster bodies=%+v", roster[2:])
	}
	full, err := s.ListRosterEvents(th.ID)
	if err != nil || len(full) != 5 || full[0].Text != prompt || full[1].Text != result {
		t.Fatalf("resume roster lost the bodies: %+v err=%v", full, err)
	}

	openings, err := s.ListTurnOpenings(th.ID)
	if err != nil || len(openings) != 3 {
		t.Fatalf("openings=%+v err=%v", openings, err)
	}
	if openings[0].UserText != human || openings[0].Final != "" || openings[0].DurationMS != 1200 || openings[0].Status != TurnDone {
		t.Fatalf("human opening=%+v", openings[0])
	}
	if openings[1].UserText != "" || openings[1].Final != "" || !openings[1].GoalContinue || openings[1].DurationMS != 3400 {
		t.Fatalf("goal opening=%+v", openings[1])
	}
	if openings[2].UserText != "" || openings[2].Final != "" || !openings[2].ScheduleContinue || openings[2].Error != "check failed" {
		t.Fatalf("schedule opening=%+v", openings[2])
	}
	stored, err := s.ListTurns(th.ID)
	if err != nil || stored[0].Final != answer || stored[1].UserText != protocol || stored[2].Final != answer {
		t.Fatalf("full turns changed: %+v err=%v", stored, err)
	}
}

func TestOpeningReadsReportAClosedStore(t *testing.T) {
	s := open(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListRosterIdentities("thread"); err == nil || !strings.Contains(err.Error(), "list roster identities") {
		t.Fatalf("roster err=%v", err)
	}
	if _, err := s.ListTurnOpenings("thread"); err == nil || !strings.Contains(err.Error(), "list turn openings") {
		t.Fatalf("turns err=%v", err)
	}
	if _, err := s.ListClientEvents("thread", 0, 0); err == nil || !strings.Contains(err.Error(), "list client events") {
		t.Fatalf("client events err=%v", err)
	}
}

func TestConversationReadsLeaveRestartCheckpointBodiesUnread(t *testing.T) {
	s := open(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	body := "checkpoint-" + strings.Repeat("c", 4096)
	visible := "visible tool result"
	rows := []Event{
		{ThreadID: th.ID, Kind: "engine_restart_checkpoint", AgentID: "manager", Text: body},
		{ThreadID: th.ID, Kind: "tool_result", AgentID: "manager", Text: visible},
		{ThreadID: th.ID, Kind: "scheduled_tool_prose_rejected", AgentID: "manager", MessageID: "rejected", Text: "unexecuted markup"},
		{ThreadID: th.ID, Kind: "schedule_fired", AgentID: "manager", Text: "Scheduled check.", SchedulePrompt: "Collect daily metrics."},
	}
	for i := range rows {
		if err := s.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	var queries []string
	if err := s.db.Callback().Query().After("gorm:query").Register("test:client_event_sql", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" || strings.Contains(tx.Statement.Table, "events") {
			queries = append(queries, tx.Statement.SQL.String())
		}
	}); err != nil {
		t.Fatal(err)
	}
	tail, more, err := s.ListTailEvents(th.ID, 0, 10)
	if err != nil || more || len(tail) != len(rows) {
		t.Fatalf("tail=%+v more=%v err=%v", tail, more, err)
	}
	client, err := s.ListClientEvents(th.ID, 0, 0)
	if err != nil || len(client) != len(rows) {
		t.Fatalf("client=%+v err=%v", client, err)
	}
	if len(queries) != 2 || !strings.Contains(queries[0], "CASE WHEN kind = 'engine_restart_checkpoint'") || !strings.Contains(queries[1], "CASE WHEN kind = 'engine_restart_checkpoint'") {
		t.Fatalf("client queries=%v", queries)
	}
	agent, err := s.ListAgentEvents(th.ID, "manager")
	if err != nil || len(agent) != len(rows) {
		t.Fatalf("agent=%+v err=%v", agent, err)
	}
	for _, page := range [][]Event{tail, client, agent} {
		if page[0].Kind != "engine_restart_checkpoint" || page[0].Text != "" || page[0].AgentID != "manager" || page[1].Text != visible {
			t.Fatalf("projection=%+v", page)
		}
		if page[2].Text != "" || page[2].Seq != rows[2].Seq || page[2].MessageID != rows[2].MessageID || page[2].Kind != rows[2].Kind {
			t.Fatalf("rejected output escaped Trace or lost its identity: %+v", page[2])
		}
		if page[3].Kind != "schedule_fired" || page[3].Text != "Scheduled check." || page[3].SchedulePrompt != "Collect daily metrics." {
			t.Fatalf("schedule_fired lost immutable prompt: %+v", page[3])
		}
	}
	stored, err := s.ListEvents(th.ID, 0, 0)
	if err != nil || len(stored) != len(rows) || stored[0].Text != body || stored[1].Text != visible || stored[2].Text != rows[2].Text {
		t.Fatalf("stored checkpoint changed: %+v err=%v", stored, err)
	}
}
