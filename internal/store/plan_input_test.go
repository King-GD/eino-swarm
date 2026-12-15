package store

import "testing"

// A matching historical turn is insufficient. Only its own initial user
// row can represent approval. Preserve later quotes and unrelated rows.
func TestLegacyPlanInputRequiresTheInitialMessageAndItsOwnApproval(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "Earlier decisions"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"authorized", "human", "no marker", "marked human", "steering"} {
		t.Run(mode, func(t *testing.T) {
			turn := &Turn{ThreadID: th.ID, UserText: "A saved request."}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			in := Message{Role: "user", Content: turn.UserText}
			if mode == "marked human" {
				in.Source = MessageSourceHuman
			}
			if mode == "steering" {
				in.EventSeq = 49
			}
			if err := s.AppendMessages(th.ID, turn.ID, []Message{{Role: "assistant", Content: turn.UserText}, in, in}); err != nil {
				t.Fatal(err)
			}
			if mode != "no marker" {
				if err := s.AppendEvent(&Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindPlanImplemented}); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "human" {
				if err := s.AppendEvent(&Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "user_message", Text: turn.UserText}); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := s.ListMessages(th.ID)
			if err != nil || len(rows) < 3 {
				t.Fatal("missing history", err)
			}
			for i, row := range rows[len(rows)-3:] {
				ok, err := s.LegacyPlanInput(row)
				if err != nil || ok != (i == 1 && mode == "authorized") {
					t.Errorf("message %d, approval=%v err=%v", i, ok, err)
				}
				for _, changed := range []func(*Message){
					func(m *Message) { m.TurnID = "different" },
					func(m *Message) { m.ThreadID = "different" },
					func(m *Message) { m.Content += " extra" },
				} {
					other := row
					changed(&other)
					if yes, err := s.LegacyPlanInput(other); err != nil || yes {
						t.Error("row acquired a different approval", err)
					}
				}
			}
		})
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.LegacyPlanInput(Message{Role: "user"}); err == nil || ok {
		t.Fatal("unverified legacy source")
	}
}
