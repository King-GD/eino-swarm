package remote

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPairedOCRAndFullText(t *testing.T) {
	text := strings.Repeat("画🌱", 5300)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), base64.StdEncoding.EncodeToString(phonePNG)) || !strings.Contains(string(raw), `"scan"`) {
			t.Error("missing OCR image or model")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"ocr","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, text)
	}))
	defer srv.Close()
	e := accountPhoneEngine(t, "chat", "scan")
	src, err := provider.NewAccountSource(accountModelsSourceID, "Fixture", srv.URL+"/v1", "token", provider.Catalog{Names: []string{"chat", "scan"}, Types: map[string]string{"chat": "chat", "scan": "ocr"}})
	if err != nil {
		t.Fatal(err)
	}
	src.SetModelPolicy(false, map[string]string{"conversation": "chat", "ocr": "scan"})
	cap := provider.RoleCapability{Supported: true, Available: true, Endpoints: []string{"chat_completions"}}
	src.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{"conversation": cap, "ocr": cap}})
	e.Providers().SetAccountSource(src)
	stage := NewStaging()
	call := func(req Request) Response {
		return HandleWith(e, config.RemoteConfig{}, stage, req, "relay", "fixture")
	}
	if !call(Request{Op: OpOCRCheck}).OK {
		t.Fatal("missing OCR support")
	}
	var tid string
	for i, op := range []string{OpStart, OpSend, OpSteer} {
		id := fmt.Sprintf("img%d", i)
		if err := stageAll(stage, id, "page.png", "image/png", phonePNG); err != nil {
			t.Fatal(err)
		}
		web, effort := "local", "low"
		resp := call(Request{Op: op, ThreadID: tid, Text: "/ocr", WebExecution: &web, Reasoning: &effort, Puts: []string{id}, ProviderID: accountModelsSourceID, Model: "chat"})
		if !resp.OK {
			t.Fatalf("%s: %s %s", op, resp.Code, resp.Error)
		}
		if tid == "" {
			tid = resp.Threads[0].ID
			saved, err := e.Store().GetThread(tid)
			if err != nil || saved.WebExecution != web || saved.ReasoningEffort != effort || saved.ProviderID != accountModelsSourceID {
				t.Fatalf("wrong draft selection: %+v %v", saved, err)
			}
		}
		var turn store.Turn
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			turn, _ = e.Store().LatestTurn(tid)
			if turn.Status != store.TurnRunning {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !turn.OCRCommand || turn.Status != store.TurnDone {
			t.Fatalf("%s: %s %s", op, turn.Status, turn.Error)
		}
		events, _ := e.Store().ListEventsByTurn(tid, turn.ID)
		var result store.Event
		for _, ev := range events {
			if ev.Kind == engine.KindOCRPage && ev.Err == "" {
				result = ev
			}
		}
		if !historyEventView(result, config.RemoteConfig{}).OCRClipped {
			t.Fatal("unmarked truncated OCR")
		}
		req := Request{Op: OpOCRText, ThreadID: tid, FromEventSeq: result.Seq, ExpectedTurn: turn.ID}
		var full string
		for {
			r := call(req)
			if !r.OK || r.OCRText == nil {
				t.Fatal(r.Error)
			}
			full += r.OCRText.Text
			if !r.OCRText.More {
				break
			}
			req.Offset = int64(r.OCRText.Next)
		}
		if full != text {
			t.Fatal("incomplete OCR text")
		}
		req.Offset = -1
		if call(req).OK {
			t.Fatal("invalid offset accepted")
		}
		req.Offset = 0
		req.ExpectedTurn = "other"
		if call(req).OK {
			t.Fatal("wrong turn accepted")
		}
		req.ExpectedTurn = turn.ID
		req.FromEventSeq = events[0].Seq
		if call(req).OK {
			t.Fatal("user input treated as OCR")
		}
	}
}

func TestPairedOCRRefusalLeavesNoThread(t *testing.T) {
	e := accountPhoneEngine(t, "chat")
	stage := NewStaging()
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("img%d", i)
		if err := stageAll(stage, id, "page.png", "image/png", phonePNG); err != nil {
			t.Fatal(err)
		}
		resp := HandleWith(e, config.RemoteConfig{}, stage, Request{Op: OpStart, Text: "/ocr", Puts: []string{id}, ProviderID: accountModelsSourceID, Model: "chat"}, "relay", "fixture")
		if resp.OK || resp.Code != "ocr_unavailable" {
			t.Fatalf("unexpected reply: %v %q", resp.OK, resp.Code)
		}
	}
	if err := stageAll(stage, "notes", "notes.txt", "text/plain", []byte("file")); err != nil {
		t.Fatal(err)
	}
	for _, puts := range [][]string{nil, {"img0", "notes"}} {
		resp := HandleWith(e, config.RemoteConfig{}, stage, Request{Op: OpStart, Text: "/ocr", Puts: puts}, "relay", "fixture")
		if resp.OK || resp.Code != "ocr_images_required" {
			t.Fatalf("mixed or missing input: %s %s", resp.Code, resp.Error)
		}
	}
	if _, err := stage.Take([]string{"img0", "img1", "notes"}); err != nil {
		t.Fatalf("refusal consumed staged images: %v", err)
	}
	rows, err := e.Store().ListThreads(true, "")
	if err != nil || len(rows) != 0 {
		t.Fatalf("rejected OCR created %d threads: %v", len(rows), err)
	}
}
