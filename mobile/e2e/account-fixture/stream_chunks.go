package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// The observer advances the real stream after checking each reached screen.
// The caller owns f.mu before and after this method.
func (f *fixture) reasoningModel(w http.ResponseWriter, r *http.Request) {
	if f.reasoningAdvance != nil {
		http.Error(w, "reasoning stream already active", http.StatusConflict)
		return
	}
	for _, part := range []string{
		"Check the evidence.",
		"\nCompare each observation against its source and keep the unresolved details visible until the final answer is ready.",
	} {
		frame, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"reasoning_content": part}}}})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", frame); err != nil {
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
		f.counts["reasoning_frames"]++
		advance := make(chan struct{})
		f.reasoningAdvance = advance
		f.mu.Unlock()
		timer := time.NewTimer(30 * time.Second)
		next := false
		select {
		case <-advance:
			next = true
		case <-r.Context().Done():
		case <-timer.C:
		}
		timer.Stop()
		f.mu.Lock()
		if f.reasoningAdvance == advance {
			f.reasoningAdvance = nil
		}
		if !next || r.Context().Err() != nil {
			return
		}
	}
	f.modelText(w, "Native reasoning answer")
}

// Deliberately separate native URLSession callbacks: the first complete frame
// advances Foundation Data's startIndex; the short second packet and incomplete
// Chinese/emoji bytes must remain valid through every later append and read.
// The caller holds f.mu, which is released between writes for fixture observers.
func (f *fixture) chunkedModel(w http.ResponseWriter, r *http.Request) {
	chunks := [][]byte{
		[]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Native streamed \"}}]}\n\n"),
		[]byte("d"),
		[]byte("ata: {\"choices\":[{\"delta\":{\"content\":\""),
		{0xe4}, {0xb8, 0xad}, // 中: one byte, then two bytes.
		{0xe6, 0x96}, {0x87}, // 文: two bytes, then one byte.
		{0xf0}, {0x9f, 0x99}, {0x82}, // 🙂: one, two, then one byte.
		[]byte(" complete\"},\"finish_reason\":\"stop\"}]}\n\n"),
		[]byte("data: [DONE]\n\n"),
	}
	for index, chunk := range chunks {
		if _, err := w.Write(chunk); err != nil {
			f.counts["model_chunk_failed"]++
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			f.counts["model_chunk_failed"]++
			return
		}
		f.counts["model_chunk_flushes"]++
		if index == len(chunks)-1 {
			break
		}
		f.mu.Unlock()
		timer := time.NewTimer(150 * time.Millisecond)
		select {
		case <-r.Context().Done():
			timer.Stop()
			f.mu.Lock()
			f.counts["model_chunk_cancelled"]++
			return
		case <-timer.C:
		}
		f.mu.Lock()
	}
	f.counts["model_successes"]++
	f.counts["model_chunked_completed"]++
}
