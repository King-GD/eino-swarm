package engine

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestSideChatLookupAfterProseDoesNotJoinTwoAnswers(t *testing.T) {
	const question = "Which unit is recorded?"
	const preamble = "Checking the reference."
	const first = "The recorded unit "
	const rest = "is millimeters."
	requests := make(chan sideChatWireRequest, 6)
	replaced := make(chan struct{})
	e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, r *http.Request, req sideChatWireRequest) {
		part := func(text string) {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q}}]}\n\n", text)
			w.(http.Flusher).Flush()
		}
		requests <- req
		w.Header().Set("Content-Type", "text/event-stream")
		if len(req.Tools) == 0 {
			part(first)
			select {
			case <-replaced:
				writeContextFlowReply(w, req.Stream, map[string]any{"content": rest}, "stop")
			case <-r.Context().Done():
			}
			return
		}
		part(preamble)
		writeSideToolCalls(w, req.Stream, sideFixtureCall("call_unit", sideChatSearchTool, `{"query":"recorded unit"}`))
	})
	thread, err := e.CreateThread("Selected reference", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var deltas []SideChatDelta
	out, err := e.StreamSideChat(ctx, thread.ID, SideChatInput{Question: question}, func(delta SideChatDelta) {
		deltas = append(deltas, delta)
		if len(deltas) == 2 && delta.Replace {
			close(replaced)
		}
	})
	// The first confirmed chunk replaces the provisional text immediately.
	// Holding the final stream proves the caller can render it before done.
	want := []SideChatDelta{{Text: preamble}, {Text: first, Replace: true}, {Text: rest}}
	if err != nil || out != first+rest || !slices.Equal(deltas, want) {
		t.Fatalf("terminal answer=%q preview=%+v err=%v", out, deltas, err)
	}
	waitSideChatResult(t, requests)
	assertSideChatAnswerRequest(t, waitSideChatResult(t, requests), question)
	assertSideChatNoMoreRequests(t, requests)
}
