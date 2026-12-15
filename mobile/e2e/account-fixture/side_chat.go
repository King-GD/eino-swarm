package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

type sideChatReceipt struct {
	Question string                    `json:"question"`
	Quote    string                    `json:"selected_quotation"`
	History  []engine.SideChatExchange `json:"earlier_side_chat"`
	Selected struct {
		Role string `json:"role"`
		Text string `json:"text"`
	} `json:"selected_message"`
}

// sideChatFixture holds each actual model stream after its first flushed delta
// so the browser can prove that terminal history, cancellation and reconnect
// are separate from seeing a piece of text.
type sideChatFixture struct {
	mu        sync.Mutex
	requests  []sideChatReceipt
	advance   chan struct{}
	cancelled int
}

func newSideChatFixture(cfg *config.Config, origin string) *sideChatFixture {
	const id = "side-chat-fixture"
	cfg.Models.Default = id
	cfg.Models.Providers = []config.Provider{{ID: id, Model: id, BaseURL: origin + "/fixture/side-chat/v1", APIMode: config.APIModeChatCompletions}}
	cfg.Swarm.AutoTitle = false
	cfg.Swarm.ScheduleAnswerCheck = false
	return &sideChatFixture{}
}

func (f *sideChatFixture) serve(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/fixture/side-chat/v1/chat/completions":
		f.model(w, r)
	case "/fixture/side-chat/state":
		f.mu.Lock()
		defer f.mu.Unlock()
		data(w, map[string]any{"requests": f.requests, "cancelled": f.cancelled})
	case "/fixture/side-chat/advance":
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != http.MethodPost || f.advance == nil {
			http.Error(w, "no pending side reply", http.StatusConflict)
			return true
		}
		close(f.advance)
		f.advance = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		return false
	}
	return true
}

func (f *sideChatFixture) model(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Messages []struct{ Content json.RawMessage }
		Tools    []struct{ Function struct{ Name string } }
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		http.Error(w, "invalid fixture request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	isSide := false
	for _, tool := range input.Tools {
		if tool.Function.Name == "search_task" {
			isSide = true
		}
	}
	if !isSide {
		sse(w, fixtureSideDelta("Main task evidence", "stop"))
		return
	}
	var receipt sideChatReceipt
	var reference string
	if len(input.Messages) != 3 || json.Unmarshal(input.Messages[1].Content, &reference) != nil ||
		json.Unmarshal([]byte(reference), &receipt) != nil || json.Unmarshal(input.Messages[2].Content, &receipt.Question) != nil {
		http.Error(w, "invalid fixture side chat input", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	if f.advance != nil {
		f.mu.Unlock()
		http.Error(w, "previous fixture side chat still running", http.StatusConflict)
		return
	}
	advance := make(chan struct{})
	f.advance = advance
	f.requests = append(f.requests, receipt)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		if f.advance == advance {
			f.advance = nil
		}
		if r.Context().Err() != nil {
			f.cancelled++
		}
		f.mu.Unlock()
	}()
	frame, _ := json.Marshal(fixtureSideDelta("**Side evidence**", ""))
	if _, err := fmt.Fprintf(w, "data: %s\n\n", frame); err != nil {
		return
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		return
	}
	select {
	case <-r.Context().Done():
	case <-advance:
		sse(w, fixtureSideDelta(" is ready.", "stop"))
	}
}

func fixtureSideDelta(text, reason string) map[string]any {
	return map[string]any{"choices": []any{map[string]any{
		"index": 0, "delta": map[string]string{"content": text}, "finish_reason": reason,
	}}}
}
