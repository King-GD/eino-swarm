package swarm

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// A streamed answer must be reported as clean prefixes of itself; the whole
// point of "accumulated text" deltas is that a UI can overwrite its pane.
func TestStreamDeltasAreCleanPrefixes(t *testing.T) {
	rec := &recorder{}
	reg := NewRegistry()
	reg.ModelBuilder = func(role, agentID string) model.BaseChatModel {
		return &chunkedModel{turns: []turnScript{{
			reasoning: []string{"let ", "me ", "think"},
			content:   []string{"Hel", "lo ", "world"},
		}}}
	}
	res, err := reg.RunWith(context.Background(),
		RunConfig{Instruction: "be terse", Task: "greet"}, rec.cb())
	if err != nil {
		t.Fatalf("RunWith: %v", err)
	}
	if res.Final != "Hello world" {
		t.Fatalf("final=%q want %q", res.Final, "Hello world")
	}

	deltas := rec.ofKind(NotifyDelta)
	want := []string{"Hel", "Hello ", "Hello world"}
	if len(deltas) != len(want) {
		t.Fatalf("got %d deltas, want %d: %+v", len(deltas), len(want), deltas)
	}
	for i, n := range deltas {
		if n.Text != want[i] {
			t.Fatalf("delta[%d]=%q want %q", i, n.Text, want[i])
		}
	}
	reasoning := rec.ofKind(NotifyReasoningDelta)
	if len(reasoning) == 0 || reasoning[len(reasoning)-1].Text != "let me think" {
		t.Fatalf("reasoning accumulation broken: %+v", reasoning)
	}
}

// Tool-call arguments used to stay inside drain until the stream ended. A
// long compose then had no event at all, so the transcript sat on the
// previous thought with no error and no stop.
func TestStreamedToolCallIsVisibleBeforeTheStreamEnds(t *testing.T) {
	rec := &recorder{}
	reg := NewRegistry()
	reg.SetHostNotify(rec.cb())
	acc := &streamAcc{reg: reg, agentID: DefaultManagerID, role: "manager"}
	idx := 0
	sr, sw := schema.Pipe[*schema.Message](4)
	saw := make(chan string, 1)
	reg.SetHostNotify(func(n Notification) {
		rec.cb()(n)
		if n.Kind == NotifyToolCallDelta {
			select {
			case saw <- n.Text:
			default:
			}
		}
	})
	go func() {
		defer sw.Close()
		sw.Send(&schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			Index:    &idx,
			ID:       "c1",
			Function: schema.FunctionCall{Name: "spawn_agent", Arguments: `{"role":`},
		}}}, nil)
		<-saw
		sw.Send(&schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			Index:    &idx,
			Function: schema.FunctionCall{Arguments: `"writer","task":"draft"}`},
		}}}, nil)
	}()
	_, calls, err := acc.drain(sr)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].ID != "c1" || !strings.Contains(calls[0].Function.Arguments, "writer") {
		t.Fatalf("merged call: %+v", calls)
	}
	deltas := rec.ofKind(NotifyToolCallDelta)
	if len(deltas) < 2 {
		t.Fatalf("want a growing preview, got %+v", deltas)
	}
	if deltas[0].Text != "spawn_agent(8)" || deltas[0].ToolCallID != "c1" {
		t.Fatalf("first preview: %+v", deltas[0])
	}
	if deltas[len(deltas)-1].Text == deltas[0].Text {
		t.Fatalf("preview did not grow: %+v", deltas)
	}
	final := rec.ofKind(NotifyToolCall)
	if len(final) != 1 || final[0].ToolCallID != "c1" || !strings.Contains(final[0].Text, "writer") {
		t.Fatalf("final call: %+v", final)
	}
}

// A gateway that resends the whole buffer in each chunk must not glue those
// copies together. Short token repeats still concatenate: that is the model
// saying the token twice, not a snapshot echo.
func TestAbsorbChunkKeepsFragmentsAndDropsResentBuffers(t *testing.T) {
	if got := absorbChunk("Hel", "lo "); got != "Hello " {
		t.Fatalf("fragment=%q", got)
	}
	if got := absorbChunk("a", "a"); got != "aa" {
		t.Fatalf("one-rune repeat=%q", got)
	}
	if got := absorbChunk("ok", "ok"); got != "okok" {
		t.Fatalf("short repeat=%q", got)
	}
	if got := absorbChunk("Hel", "Hello"); got != "Hello" {
		t.Fatalf("snapshot=%q", got)
	}
	resent := "status update from the run"
	if utf8.RuneCountInString(resent) < resentMinRunes {
		t.Fatalf("fixture shorter than the resend threshold: %d", utf8.RuneCountInString(resent))
	}
	if got := absorbChunk(resent, resent); got != resent {
		t.Fatalf("resent buffer=%q", got)
	}
	if got := absorbChunk("", "Hel"); got != "Hel" {
		t.Fatalf("empty prev=%q", got)
	}
	if got := absorbChunk("Hel", ""); got != "Hel" {
		t.Fatalf("empty chunk=%q", got)
	}
}

func TestCumulativeStreamChunksDoNotRepeatTheAnswer(t *testing.T) {
	rec := &recorder{}
	reg := NewRegistry()
	reg.ModelBuilder = func(role, agentID string) model.BaseChatModel {
		return &chunkedModel{turns: []turnScript{{
			reasoning: []string{"think ", "think it through", "think it through"},
			content:   []string{"status ", "status update", "status update"},
		}}}
	}
	res, err := reg.RunWith(context.Background(),
		RunConfig{Instruction: "be terse", Task: "report"}, rec.cb())
	if err != nil {
		t.Fatalf("RunWith: %v", err)
	}
	if res.Final != "status update" {
		t.Fatalf("final=%q", res.Final)
	}
	deltas := rec.ofKind(NotifyDelta)
	if len(deltas) != 2 || deltas[0].Text != "status " || deltas[1].Text != "status update" {
		t.Fatalf("deltas=%v", textsOf(deltas))
	}
	if strings.Count(deltas[1].Text, "status update") != 1 {
		t.Fatalf("snapshot glued on: %q", deltas[1].Text)
	}
	reasoning := rec.ofKind(NotifyReasoningDelta)
	if len(reasoning) != 2 || reasoning[1].Text != "think it through" {
		t.Fatalf("reasoning=%v", textsOf(reasoning))
	}
}
