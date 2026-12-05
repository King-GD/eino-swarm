package remote

import (
	"encoding/json"
	"strings"
	"testing"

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
