package engine

import (
	"errors"
	"io"
	"net/http"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestSideChatKeepsVisibleTextAtAnOutputLimit(t *testing.T) {
	const incomplete = `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}` + "\n\n"
	cases := []struct {
		name, mode, frames, want string
	}{
		{
			name: "visible Responses answer", mode: config.APIModeResponses,
			frames: `data: {"type":"response.output_text.delta","delta":"The first recorded value is 14."}` + "\n\n" + incomplete,
			want:   "The first recorded value is 14.…",
		},
		{
			name: "already clipped", mode: config.APIModeResponses,
			frames: `data: {"type":"response.output_text.delta","delta":"The first recorded value is…"}` + "\n\n" + incomplete,
			want:   "The first recorded value is…",
		},
		{
			name: "reasoning only", mode: config.APIModeResponses,
			frames: `data: {"type":"response.reasoning_summary_text.delta","delta":"private reasoning"}` + "\n\n" + incomplete,
		},
		{
			name: "unsettled lookup with a preamble", mode: config.APIModeResponses,
			frames: `data: {"type":"response.output_text.delta","delta":"Checking the record."}` + "\n\n" +
				`data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"call_value","name":"search_task"}}` + "\n\n" + incomplete,
		},
		{
			name: "visible Chat Completions answer", mode: config.APIModeChatCompletions,
			frames: `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"Available evidence"},"finish_reason":"length"}]}` + "\n\ndata: [DONE]\n\n",
			want:   "Available evidence…",
		},
		{
			name: "unfinished Chat Completions lookup", mode: config.APIModeChatCompletions,
			frames: `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_value","type":"function","function":{"name":"search_task","arguments":"{"}}]},"finish_reason":"length"}]}` + "\n\ndata: [DONE]\n\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan sideChatWireRequest, 4)
			e := newSideChatHTTPEngine(t, tc.mode, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
				requests <- req
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.frames)
			})
			thread, err := e.CreateThread("Recorded values", "", "")
			if err != nil {
				t.Fatal(err)
			}
			input := SideChatInput{Question: "What values are available?"}
			answer, err := e.StreamSideChat(t.Context(), thread.ID, input, func(SideChatDelta) {})
			if answer != tc.want || (tc.want == "" && !errors.Is(err, swarm.ErrOutputBudget)) || (tc.want != "" && err != nil) {
				t.Fatalf("side chat returned %q, %v", answer, err)
			}
			waitSideChatResult(t, requests)
			assertSideChatNoMoreRequests(t, requests)
		})
	}
}
