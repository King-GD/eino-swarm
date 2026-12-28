package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
)

func TestSelectionTranslationStreamCorrectsOnlyMalformedOutput(t *testing.T) {
	const good = "密封。\n\nEnglish: Close tightly.\nExample: Seal it. 密封好。"
	for _, tc := range []struct {
		name, first, second string
		replace             bool
	}{
		{"no translation", "In context\nClose tightly.\nExample: Seal it. 密封好。", good, false},
		{"wrong order", "密封\nExample: Seal it. 密封好。\nEnglish: Close tightly.", good, true},
		{"missing explanation", "密封。", good, true},
		{"still wrong", "Foreign output\nExample: 例句", "Only English\n示例", false},
		{"empty explanation", "密封。\nEnglish: \nExample: Close tightly.", good, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
				n := calls.Add(1)
				if !req.Stream || len(req.Tools) > 0 || req.ToolChoice != "none" || len(req.Messages) != 2 || n > 2 {
					t.Error("invalid translation request")
					w.WriteHeader(400)
					return
				}
				out := tc.first
				if n == 2 {
					out = tc.second
				}
				writeContextFlowReply(w, true, map[string]any{"role": "assistant", "content": out}, "stop")
			})
			e.cfg.Swarm.SelectionTranslation = true
			thread, err := e.CreateThread("translation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var preview string
			replaced := false
			got, err := e.StreamSelectionTranslation(t.Context(), thread.ID, SelectionTranslationInput{Text: "seal", Mode: "zh"}, func(d TranslationDelta) {
				if d.Replace {
					preview = ""
					replaced = true
				}
				if strings.HasPrefix(d.Text, "In context") || strings.HasPrefix(d.Text, "Foreign") {
					t.Error("English-only opening leaked")
				}
				preview += d.Text
			})
			if calls.Load() != 2 || replaced != tc.replace {
				t.Fatalf("calls %d, replace %v: %v", calls.Load(), replaced, err)
			}
			if tc.second != good {
				if got != "" || preview != "" || DescribeTranslationFailure(err).Reason != "format" {
					t.Fatalf("bad output accepted %q %q %v", got, preview, err)
				}
			} else if err != nil || got != good || preview != got {
				t.Fatalf("result=%q, preview=%q, err=%v", got, preview, err)
			}
		})
	}
}

func TestSelectionTranslationStreamFixedRouteAndCancellation(t *testing.T) {
	var calls atomic.Int32
	e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, r *http.Request, req sideChatWireRequest) {
		calls.Add(1)
		if r.URL.Path != "/translations" || req.Model != "translation" || !req.Stream || len(req.Tools) != 0 {
			t.Error("wrong fixed route")
		}
		writeContextFlowReply(w, true, map[string]any{"content": "译文\nEnglish: Reading."}, "stop")
	})
	e.cfg.Swarm.SelectionTranslation = true
	e.cfg.Product.Mode = config.ProductModeFOFA
	src := accountCatalog(t, e.cfg.Models.Providers[0].BaseURL, "conversation")
	src.SetRoles([]provider.AccountRole{{ID: "conversation", Enabled: true}, {ID: "translation", Enabled: true}})
	e.pool.SetAccountSource(src)
	thread, err := e.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.store.UpdateThread(thread.ID, map[string]any{"provider_id": accountCatalogID, "model": "conversation"}); err != nil {
		t.Fatal(err)
	}
	for _, stop := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		var preview string
		got, err := e.StreamSelectionTranslation(ctx, thread.ID, SelectionTranslationInput{Mode: "bilingual", Text: "Reading."}, func(d TranslationDelta) {
			preview += d.Text
			if stop {
				cancel()
			}
		})
		cancel()
		if preview == "" || stop && (!errors.Is(err, context.Canceled) || got != "") || !stop && (got != preview || err != nil) {
			t.Fatalf("stop %v, result %q preview %q: %v", stop, got, preview, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected retry: %d calls", calls.Load())
	}
}

func TestSelectionTranslationStreamLimitsAndFailure(t *testing.T) {
	for _, mode := range []string{"empty", "tool", "length", "oversized", "denied", "interrupted"} {
		t.Run(mode, func(t *testing.T) {
			var count atomic.Int32
			e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
				count.Add(1)
				msg := map[string]any{"content": "正常\nEnglish: A normal answer."}
				finish := "stop"
				switch mode {
				case "empty":
					msg["content"] = " "
				case "tool":
					msg["tool_calls"] = []any{map[string]any{"index": 0, "type": "function", "id": "test", "function": map[string]string{"name": "unexpected", "arguments": "{}"}}}
				case "length":
					finish = "length"
				case "oversized":
					msg["content"] = strings.Repeat("译", selectionTranslationMaxOutputRunes+1)
				case "denied":
					http.Error(w, "secret", 403)
					return
				case "interrupted":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"草稿\"}}]}\n\ndata: invalid\n\n")
					return
				}
				writeContextFlowReply(w, true, msg, finish)
			})
			e.cfg.Swarm.SelectionTranslation = true
			thread, err := e.CreateThread("translation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			got, err := e.StreamSelectionTranslation(t.Context(), thread.ID, SelectionTranslationInput{Text: "source"}, func(d TranslationDelta) {
				if mode == "oversized" {
					t.Error("output cap ignored")
				}
			})
			if err == nil || got != "" || count.Load() != 1 || errors.Is(err, io.EOF) {
				t.Fatalf("accepted or retried %q %v calls=%d", got, err, count.Load())
			}
		})
	}
}

func TestSelectionTranslationStreamResponses(t *testing.T) {
	const answer = "调低\n\nEnglish: Reduce the level."
	e := newSideChatHTTPEngine(t, config.APIModeResponses, func(w http.ResponseWriter, r *http.Request, req sideChatWireRequest) {
		if !req.Stream || len(req.Tools) != 0 || req.MaxOutputTokens > selectionTranslationMaxTokens || !strings.Contains(string(req.Input), "English:") {
			t.Errorf("translation mode or limit lost: %+v", req)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"private\"}\n\n")
		for _, part := range []string{"调", "低", "\n\nEnglish: Reduce the level."} {
			fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", part)
		}
		fmt.Fprintf(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"private"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}}`+"\n\n", answer)
	})
	e.cfg.Swarm.SelectionTranslation = true
	thread, err := e.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var preview string
	got, err := e.StreamSelectionTranslation(t.Context(), thread.ID, SelectionTranslationInput{Mode: "bilingual", Text: "turn down"}, func(d TranslationDelta) { preview += d.Text })
	if err != nil || got != answer || preview != answer {
		t.Fatalf("got=%q preview=%q err=%v", got, preview, err)
	}
}
