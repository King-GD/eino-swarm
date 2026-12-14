package remote

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestVerifiedGoalKeepsItsResultReferenceInPhoneHistoryAndLivePush(t *testing.T) {
	cfg := config.RemoteConfig{EventChars: 12}
	ev := store.Event{ThreadID: "thread", TurnID: "turn", Seq: 40, Kind: engine.KindGoalComplete, AgentID: swarm.DefaultManagerID}
	proof := `{"verification_call_id":"exec-check","verification_seq":38}`
	ev.Text = `{"summary":"` + strings.Repeat("验收摘要", 100) + `",` + proof[1:]
	if got := eventView(ev, config.RemoteConfig{}).Text; got != ev.Text {
		t.Fatalf("unclipped event changed: %q", got)
	}
	if got := eventView(ev, cfg).Text; got != proof {
		t.Fatalf("history evidence = %q, want %s", got, proof)
	}
	large := ev
	large.Text = `{"summary":"` + strings.Repeat("x", config.DefaultRemoteEventChars) + `",` + proof[1:]
	if got := historyEventView(large, config.RemoteConfig{EventChars: config.DefaultRemoteEventChars * 2}).Text; got != proof {
		t.Fatalf("older history evidence = %q, want %s", got, proof)
	}
	frame, ok := encodeEventPush("relay", "session", ev.ThreadID, ev, cfg)
	var push Response
	if !ok || json.Unmarshal(frame, &push) != nil || push.Event == nil || push.Event.Text != proof {
		t.Fatalf("live evidence was clipped: %s", frame)
	}
	for _, bad := range []string{
		`{"summary":"An ordinary completed goal"}`, `{"verification_seq":38,`,
		`{"verification_call_id":"exec-check","verification_seq":40}`,
		`{"verification_call_id":"exec-check","verification_seq":0}`,
		`{"verification_call_id":"` + strings.Repeat("a", config.DefaultRemoteSummaryChars+1) + `","verification_seq":38}`,
	} {
		invalid := ev
		invalid.Text = bad
		if got := eventView(invalid, cfg).Text; got != truncate(bad, 12) {
			t.Fatalf("incomplete proof was promoted: %q", got)
		}
	}
	for _, foreign := range []store.Event{
		{Kind: ev.Kind, Text: ev.Text, Seq: ev.Seq, AgentID: "worker", TurnID: ev.TurnID},
		{Kind: ev.Kind, Text: ev.Text, Seq: ev.Seq, AgentID: ev.AgentID},
	} {
		if got := eventView(foreign, cfg).Text; got != truncate(ev.Text, 12) {
			t.Fatalf("unbound proof was promoted: %q", got)
		}
	}
}

func TestGoalProgressKeepsUsableCountsWhenPhoneHistoryIsClipped(t *testing.T) {
	ev := store.Event{ThreadID: "thread", TurnID: "turn", Seq: 24, AgentID: swarm.DefaultManagerID, Kind: engine.KindGoalProgress}
	ev.Text = `{"goal_seq":3,"items":[{"criterion":"Inspect all inputs","done":true,"evidence":"` + strings.Repeat("采集证据", 1100) + `"},{"criterion":"Review","done":false}],"ready":false,"next_step":"Review the output."}`
	if !carriesWatchStatus(ev.Kind) {
		t.Fatal("phone push omitted updated schedule status")
	}
	for _, limit := range []int{1, 150, config.DefaultRemoteEventChars * 2} {
		cfg := config.RemoteConfig{EventChars: limit}
		history := historyEventView(ev, cfg)
		data, ok := encodeEventPush("relay", "session", ev.ThreadID, ev, cfg)
		var push Response
		if !ok || json.Unmarshal(data, &push) != nil || push.Event == nil || push.Event.Text != history.Text {
			t.Fatal("history differs from live delivery")
		}
		var body struct {
			Passed, Total int
			Clipped       bool
			NextStep      string `json:"next_step"`
		}
		if json.Unmarshal([]byte(history.Text), &body) != nil || body.Passed != 1 || body.Total != 2 || !body.Clipped || limit >= 150 && body.NextStep != "Review the output." || strings.Contains(history.Text, "采集证据") {
			t.Errorf("bad projection: %.200s", history.Text)
		}
	}
	ev.Text = `{"items":[{"criterion":"Inspect inputs","done":false}],"next_step":"Check all inputs."}`
	if eventView(ev, config.RemoteConfig{}).Text != ev.Text {
		t.Error("short receipt was changed")
	}
	ev.Text = "{"
	if eventView(ev, config.RemoteConfig{}).Text != "" {
		t.Error("invalid JSON reached the phone")
	}
}

func TestOrdinaryGoalProgressAndCompletionReachEncryptedWatchAndReopen(t *testing.T) {
	e := testEngine(t)
	e.Config().Swarm.AutoTitle = false
	e.Config().Memory.Enabled, e.Config().Memory.AutoReview = false, false
	th, err := e.CreateThread("Review results", "", "")
	if err != nil {
		t.Fatal(err)
	}
	link := newFollowupRelay(t, e)
	watch := Request{ID: "initial", Op: OpWatch, ThreadID: th.ID, CompactHistory: true, IncludeDetail: true}
	ready := link.rpc(t, watch)
	if !ready.OK || ready.Detail == nil {
		t.Fatal("watch did not open")
	}
	turn, err := e.StartTurn(th.ID, "/goal Collect the assigned results.")
	if err != nil {
		t.Fatal(err)
	}
	var last, completed int64
	live := map[int64]string{}
	deadline := time.After(15 * time.Second)
	for completed == 0 {
		got := link.receive(t, deadline)
		ev := got.Event
		if ev == nil || ev.TurnID != turn.ID {
			continue
		}
		switch ev.Kind {
		case engine.KindGoalProgress:
			var proof store.GoalProgress
			if ev.Seq <= last || got.Status == nil || json.Unmarshal([]byte(ev.Text), &proof) != nil || len(proof.Items) != 1 || proof.Ready != (last != 0) || proof.Ready != (proof.NextStep == "") {
				t.Fatalf("unexpected progress %+v (%+v)", ev, got.Status)
			}
			saved, err := e.Store().GetEvent(th.ID, ev.Seq)
			if err != nil || saved.Text != ev.Text || saved.Kind != ev.Kind || saved.TurnID != turn.ID {
				t.Fatalf("phone progress does not match storage %v", err)
			}
			last = ev.Seq
			live[ev.Seq] = ev.Text
		case engine.KindGoalComplete:
			var ref struct {
				Seq int64 `json:"progress_seq"`
			}
			if len(live) != 2 || json.Unmarshal([]byte(ev.Text), &ref) != nil || ref.Seq != last || ev.Seq <= last {
				t.Fatalf("missing acceptance reference after %d checks: %+v", len(live), ev)
			}
			completed = ev.Seq
			live[ev.Seq] = ev.Text
		}
	}
	watch.ID = "reopen"
	ready = link.rpc(t, watch)
	if !ready.OK || ready.Detail == nil || !ready.Detail.GoalComplete {
		t.Fatal("missing completion after reopen")
	}
	// Reopen delivers a bounded tail. Follow the phone's compact history
	// cursor to recover an initial checklist outside that first page.
	before := ready.HistoryBefore
	if before == 0 && len(ready.Events) > 0 {
		before = ready.Events[0].Seq
	}
	for page := ready; ; {
		for _, ev := range page.Events {
			if text, ok := live[ev.Seq]; ok && text == ev.Text && ev.TurnID == turn.ID {
				delete(live, ev.Seq)
			}
		}
		if len(live) == 0 || !page.More || before <= 0 {
			break
		}
		page = link.rpc(t, Request{ID: fmt.Sprintf("earlier-%d", before), Op: OpLog, ThreadID: th.ID, Before: before, CompactHistory: true})
		if !page.OK || page.Seq >= before {
			t.Fatalf("cursor %d did not advance: %+v", before, page)
		}
		before = page.Seq
	}
	if len(live) != 0 {
		t.Fatalf("history missed %d live receipts", len(live))
	}
}

func TestGoalCompletionClippingPreservesOnlyValidChecklistReferences(t *testing.T) {
	ev := store.Event{ThreadID: "thread", TurnID: "turn", AgentID: swarm.DefaultManagerID, Seq: 51, Kind: engine.KindGoalComplete}
	for _, tc := range []struct {
		fields string
		valid  bool
	}{
		{`"progress_seq":42`, true},
		{`"progress_seq":-1`, false},
		{`"progress_seq":51`, false},
		{`"progress_seq":42,"verification_call_id":"other","verification_seq":50`, false},
	} {
		ev.Text = `{"summary":"a long summary that must be clipped",` + tc.fields + "}"
		want := truncate(ev.Text, 7)
		if tc.valid {
			want = `{"progress_seq":42}`
		}
		if got := clipGoalCompletion(ev, 7); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}
