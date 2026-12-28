package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

func TestPhoneCancelBeforePublicationSuppressesAnAlreadyComputedTranslation(t *testing.T) {
	eng := testEngine(t)
	if err := eng.Config().Update(func(settings *config.Config) error { settings.Swarm.SelectionTranslation = true; return nil }); err != nil {
		t.Fatal(err)
	}
	thread, err := eng.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"other", "selected"} {
		t.Run(target, func(t *testing.T) {
			pump, replies := catalogPump(t, eng)
			ready := make(chan Response, 1)
			release := make(chan struct{})
			defer close(release)
			request := Request{ID: "selected", Op: OpTranslateSelection, ThreadID: thread.ID, Text: "Selected passage"}
			pump.startTranslationWith(request, func(ctx context.Context, owner *engine.Engine, req Request, path, session string) Response {
				result := handleSelectionTranslation(ctx, owner, req, path, session)
				ready <- result
				<-release
				return result
			})
			computed := takeCatalogReply(t, ready)
			if !computed.OK || computed.Translation == "" {
				t.Fatal("missing provider result")
			}
			dispatchCatalog(pump, Request{ID: "cancel", Op: OpCancelTranslation, CallID: target})
			if ack := takeCatalogReply(t, replies); !ack.OK || ack.ID != "cancel" {
				t.Fatal(ack)
			}
			release <- struct{}{}
			got := takeCatalogReply(t, replies)
			if got.ID != request.ID || (target == request.ID && (got.OK || got.Translation != "" || got.Code != "selection_translation_cancelled")) ||
				(target != request.ID && (!got.OK || got.Translation != computed.Translation)) {
				t.Fatalf("wrong translation outcome: ok=%v code=%q hasText=%v", got.OK, got.Code, got.Translation != "")
			}
		})
	}
}

func TestPhoneSelectionTranslationDoesNotCreateATurn(t *testing.T) {
	e := testEngine(t)
	if err := e.Config().Update(func(c *config.Config) error { c.Swarm.SelectionTranslation = true; return nil }); err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	resp := Handle(e, config.RemoteConfig{}, Request{ID: "tr", Op: "translate_selection", ThreadID: thread.ID, Text: "Keep two hosts."}, "relay", "session")
	raw, _ := json.Marshal(resp)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	if !resp.OK || fields["translation"] == nil {
		t.Fatalf("translation: %s", raw)
	}
	turns, err := e.Store().ListTurns(thread.ID)
	if err != nil || len(turns) != 0 {
		t.Fatalf("translation created turns: %v, %v", turns, err)
	}
}

// The real provider boundary must stay tool-free and leave conversation history alone.
func TestPhoneSelectionUsesPCModelAndBoundsPrivateFailures(t *testing.T) {
	for _, tc := range []struct {
		name, output, code string
		status             int
		before, after      string
		mode, text, prompt string
	}{
		{name: "success", output: "保留两台主机。", status: 200},
		{name: "to English", mode: "en", text: "请保存。", prompt: "natural English", output: "Please save.", status: 200},
		{name: "bilingual", mode: "bilingual", text: "check in", before: "Please ", after: " here.", prompt: "English:", output: "A reading\n释义", status: 200},
		{name: "with context", output: "译文\n要点", status: 200, before: "They said, “", after: "” Then they left."},
		{name: "escaped frame", output: strings.Repeat("<", 12000), status: 200, code: "selection_translation_too_long"},
		{name: "empty", status: 200, code: "selection_translation_unavailable"},
		{name: "upstream secret", status: 401, code: "selection_translation_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]string{"text": "Keep two hosts.", "before": tc.before, "after": tc.after}
			if tc.text != "" {
				want["text"] = tc.text
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Model    string                           `json:"model"`
					Tools    []any                            `json:"tools"`
					Messages []struct{ Role, Content string } `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Model != "phone-fixture" || len(request.Tools) != 0 || len(request.Messages) != 2 || request.Messages[1].Role != "user" {
					t.Errorf("unexpected model request: %+v", request)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if request.Messages[0].Role != "system" || !strings.Contains(request.Messages[0].Content, tc.prompt) {
					t.Errorf("wrong mode %q at model: %q", tc.mode, request.Messages[0].Content)
				}
				var got map[string]string
				if err := json.Unmarshal([]byte(request.Messages[1].Content), &got); err != nil || !maps.Equal(got, want) {
					t.Errorf("model input = %q, want %v", request.Messages[1].Content, want)
				}
				if tc.status != 200 {
					http.Error(w, "private-upstream-key", tc.status)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": tc.output}, "finish_reason": "stop"}}})
			}))
			defer server.Close()
			e := catalogEngine(t, config.Provider{ID: "translation-fixture", Model: "phone-fixture", BaseURL: server.URL, APIMode: config.APIModeChatCompletions})
			if err := e.Config().Update(func(c *config.Config) error { c.Swarm.SelectionTranslation = true; return nil }); err != nil {
				t.Fatal(err)
			}
			thread, err := e.CreateThread("translation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			// Dispatch the phone's wire format so mismatched JSON keys fail here.
			input := map[string]any{"id": "tr", "op": OpTranslateSelection, "thread_id": thread.ID, "text": want["text"]}
			if tc.mode != "" {
				input["translation_mode"] = tc.mode
			}
			if tc.before != "" || tc.after != "" {
				input["context"] = map[string]string{"before": tc.before, "after": tc.after}
			}
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			p, replies := catalogPump(t, e)
			defer p.Close()
			p.Dispatch(body)
			resp := takeCatalogReply(t, replies)
			if resp.Code != tc.code || resp.OK != (tc.code == "") {
				t.Fatalf("response: %+v", resp)
			}
			if tc.code == "" && resp.Translation != tc.output {
				t.Fatalf("translation=%q", resp.Translation)
			}
			raw, _ := json.Marshal(resp)
			var receipt struct {
				Mode    string                     `json:"translation_mode"`
				Failure *engine.TranslationFailure `json:"translation_failure"`
			}
			if json.Unmarshal(raw, &receipt) != nil || receipt.Mode != tc.mode {
				t.Fatalf("missing translation mode in %s", raw)
			}
			switch {
			case tc.status == http.StatusUnauthorized:
				if receipt.Failure == nil || receipt.Failure.Reason != "http" || receipt.Failure.HTTPStatus != tc.status {
					t.Fatalf("missing provider status: %s", raw)
				}
			case tc.name == "empty":
				if receipt.Failure == nil || receipt.Failure.Reason != "empty" {
					t.Fatalf("missing empty answer reason: %s", raw)
				}
			case receipt.Failure != nil:
				t.Fatalf("unexpected translation failure: %+v", receipt.Failure)
			}
			if strings.Contains(string(raw), "private-upstream-key") || strings.Contains(string(raw), server.URL) || len(raw) > plaintextBudget() {
				t.Fatal("unsafe response")
			}
			turns, err := e.Store().ListTurns(thread.ID)
			if err != nil || len(turns) != 0 {
				t.Fatalf("translation changed history: %v %v", turns, err)
			}
		})
	}
}

func TestPhoneSelectionValidationAndCancellation(t *testing.T) {
	e := testEngine(t)
	if err := e.Config().Update(func(c *config.Config) error { c.Swarm.SelectionTranslation = true; return nil }); err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		req  Request
		code string
	}{
		{Request{V: ProtocolV + 1, Op: OpTranslateSelection}, "bad_version"},
		{Request{Op: OpTranslateSelection, ThreadID: thread.ID}, "bad_request"},
		{Request{Op: OpTranslateSelection, ThreadID: thread.ID, Text: "ok", TranslationMode: "untrusted"}, "bad_request"},
		{Request{Op: OpTranslateSelection, ThreadID: thread.ID, Text: strings.Repeat("字", 8001)}, "selection_translation_too_long"},
		{Request{Op: OpTranslateSelection, ThreadID: thread.ID, Text: "Text", SelectionContext: engine.SelectionContext{After: strings.Repeat("字", 241)}}, "selection_translation_too_long"},
		{Request{Op: OpTranslateSelection, ThreadID: "missing", Text: "Text"}, "not_found"},
	} {
		if r := Handle(e, config.RemoteConfig{}, tc.req, "relay", "s"); r.Code != tc.code {
			t.Fatalf("got %+v want %s", r, tc.code)
		}
	}
	for _, deadline := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		code := "selection_translation_cancelled"
		if deadline {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			code = "selection_translation_timeout"
		} else {
			cancel()
		}
		resp := handleSelectionTranslation(ctx, e, Request{ID: "cancelled", ThreadID: thread.ID, Text: "Text"}, "relay", "s")
		cancel()
		if resp.Code != code {
			t.Fatalf("context failure: %+v", resp)
		}
	}
	if r := handleSelectionTranslation(context.Background(), e, Request{V: ProtocolV + 1}, "relay", "s"); r.Code != "bad_version" {
		t.Fatal(r)
	}
	e.BeginRestore()
	if r := handleSelectionTranslation(context.Background(), e, Request{Text: "Text"}, "relay", "s"); r.OK || r.Code != "restoring" {
		t.Fatal(r)
	}
	if r := Handle(e, config.RemoteConfig{}, Request{Op: OpTranslateSelection, Text: "Text"}, "relay", "s"); r.OK || r.Code != "restoring" {
		t.Fatalf("startup admission: %+v", r)
	}
}

func TestPhoneSelectionDoesNotBlockStopAndOnlyMatchingCancelStopsUpstream(t *testing.T) {
	for _, closeLink := range []bool{false, true} {
		t.Run(fmt.Sprint("close=", closeLink), func(t *testing.T) {
			entered, left := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(entered)
				<-r.Context().Done()
				close(left)
			}))
			defer server.Close()
			e := catalogEngine(t, config.Provider{ID: "fixture", Model: "fixture", BaseURL: server.URL, APIMode: config.APIModeChatCompletions})
			if err := e.Config().Update(func(c *config.Config) error { c.Swarm.SelectionTranslation = true; return nil }); err != nil {
				t.Fatal(err)
			}
			thread, err := e.CreateThread("translation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			p, replies := catalogPump(t, e)
			for _, id := range []string{"", strings.Repeat("x", 257)} {
				dispatchCatalog(p, Request{ID: id, Op: OpTranslateSelection})
				if r := takeCatalogReply(t, replies); r.Code != "bad_request" {
					t.Fatalf("bad id: %+v", r)
				}
			}
			dispatchCatalog(p, Request{ID: "translation", Op: OpTranslateSelection, ThreadID: thread.ID, Text: "Keep two hosts."})
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("translation did not reach model")
			}
			dispatchCatalog(p, Request{ID: "stop", Op: OpStop, ThreadID: thread.ID})
			if r := takeCatalogReply(t, replies); r.ID != "stop" {
				t.Fatalf("Stop blocked: %+v", r)
			}
			dispatchCatalog(p, Request{ID: "other", Op: OpTranslateSelection})
			if r := takeCatalogReply(t, replies); r.Code != "selection_translation_busy" {
				t.Fatalf("parallel call: %+v", r)
			}
			dispatchCatalog(p, Request{ID: "wrong-cancel", Op: OpCancelTranslation, CallID: "other"})
			if r := takeCatalogReply(t, replies); !r.OK {
				t.Fatal(r)
			}
			select {
			case <-left:
				t.Fatal("wrong cancellation stopped the model")
			default:
			}
			if closeLink {
				p.Close()
			} else {
				dispatchCatalog(p, Request{ID: "cancel", Op: OpCancelTranslation, CallID: "translation"})
				found := map[string]Response{}
				for range 2 {
					r := takeCatalogReply(t, replies)
					found[r.ID] = r
				}
				if !found["cancel"].OK || found["translation"].Code != "selection_translation_cancelled" {
					t.Fatalf("cancel replies: %+v", found)
				}
			}
			select {
			case <-left:
			case <-time.After(time.Second):
				t.Fatal("HTTP model request survived cancellation")
			}
			p.Close()
			dispatchCatalog(p, Request{ID: "closed", Op: OpTranslateSelection})
			select {
			case r := <-replies:
				t.Fatalf("late reply after Close: %+v", r)
			default:
			}
		})
	}
}

func TestPhoneSelectionRequiresWorkAuthorization(t *testing.T) {
	p, replies := catalogPump(t, testEngine(t))
	p.allow = func() (bool, bool) { return false, false }
	dispatchCatalog(p, Request{ID: "refuse", Op: OpTranslateSelection})
	if r := takeCatalogReply(t, replies); r.Code != "login_required" {
		t.Fatalf("work admission: %+v", r)
	}
	dispatchCatalog(p, Request{ID: "cancel", Op: OpCancelTranslation})
	if r := takeCatalogReply(t, replies); !r.OK {
		t.Fatalf("cancellation should remain available: %+v", r)
	}
}

func TestPairedPhoneCannotTranslateAfterTheHostSwitchesItOff(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("Read a quote", "", "")
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Op: OpTranslateSelection, ThreadID: thread.ID, Text: "Selected text."}
	if resp := Handle(e, config.RemoteConfig{}, req, "relay", "session"); resp.OK || resp.Code != "selection_translation_disabled" {
		t.Fatalf("disabled RPC: %+v", resp)
	}
}

func TestPhoneSelectionTranslationSealedStream(t *testing.T) {
	const first, last = "已经保存。", "\n\nEnglish: Saved."
	release := make(chan struct{})
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
		if !req.Stream || len(req.Tools) > 0 || len(req.Messages) != 2 {
			t.Error("wrong model input")
		}
		writePhoneSideChatDelta(w, first)
		select {
		case <-release:
			writePhoneSideChatDelta(w, last)
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		case <-r.Context().Done():
		}
	})
	e.Config().Swarm.SelectionTranslation = true
	thread, err := e.CreateThread("translation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newHostLinkRelay(t, e).phone(t)
	request := Request{ID: "read", Op: OpTranslateSelection, ThreadID: thread.ID, TranslationStream: true, TranslationMode: "bilingual", Text: "Saved."}
	phone.send(t, request)
	take := func() Response { return phone.receive(t, func(r Response) bool { return r.ID == request.ID }) }
	for i, want := range []string{first, last} {
		got := take()
		if !got.OK || got.Op != OpTranslationDelta || got.TranslationDelta == nil || got.TranslationDelta.Text != want || got.TranslationMode != request.TranslationMode || got.ThreadID != thread.ID || got.Translation != "" || got.Seq != 0 || got.Event != nil {
			t.Fatalf("bad preview: %+v", got)
		}
		if i == 0 {
			close(release)
		}
	}
	if got := take(); !got.OK || got.Translation != first+last || got.TranslationDelta != nil {
		t.Fatalf("bad terminal: %+v", got)
	}
}

func TestPhoneSelectionTranslationStopsAfterPreview(t *testing.T) {
	for _, mode := range []string{"cancel", "revoke", "disconnect", "send failure"} {
		t.Run(mode, func(t *testing.T) {
			release, left := make(chan struct{}), make(chan struct{})
			e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
				defer close(left)
				writePhoneSideChatDelta(w, "第一段")
				select {
				case <-release:
					writePhoneSideChatDelta(w, "不应显示")
				case <-r.Context().Done():
				}
				<-r.Context().Done()
			})
			e.Config().Swarm.SelectionTranslation = true
			thread, err := e.CreateThread("translation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			p, replies := catalogPump(t, e)
			var revoked atomic.Bool
			p.allow = func() (bool, bool) { return !revoked.Load(), false }
			if mode == "send failure" {
				send := p.send
				p.send = func(b []byte) error {
					if strings.Contains(string(b), "translation_delta") {
						return io.ErrClosedPipe
					}
					return send(b)
				}
			}
			dispatchCatalog(p, Request{ID: "job", Op: OpTranslateSelection, ThreadID: thread.ID, Text: "First", TranslationStream: true, TranslationMode: "zh"})
			if mode != "send failure" {
				if r := takeCatalogReply(t, replies); r.TranslationDelta == nil || r.TranslationDelta.Text != "第一段" {
					t.Fatalf("no preview: %+v", r)
				}
			}
			want := "selection_translation_cancelled"
			switch mode {
			case "cancel":
				dispatchCatalog(p, Request{ID: "stop", Op: OpCancelTranslation, CallID: "job"})
				if r := takeCatalogReply(t, replies); r.ID != "stop" || !r.OK {
					t.Fatal(r)
				}
			case "revoke":
				want = "login_required"
				revoked.Store(true)
				close(release)
			case "disconnect":
				p.Close()
			}
			if mode != "disconnect" {
				if r := takeCatalogReply(t, replies); r.Code != want || r.Translation != "" || r.TranslationDelta != nil {
					t.Fatalf("late result: %+v", r)
				}
			}
			waitPhoneSideChat(t, left, "translation upstream cancellation")
			p.Close()
			if len(replies) > 0 {
				t.Fatal("late frame")
			}
		})
	}
}
