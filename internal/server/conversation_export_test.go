package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The preview, local files and public link must all mean the same saved
// messages even when more activity arrives while the dialog is open.
func TestConversationExportRequiresAnUnchangedSelection(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	base := "/api/threads/" + id
	h.json("PATCH", base, map[string]any{"title": "记录 / 复核"}, 200)
	turn := store.Turn{ThreadID: id, Status: store.TurnDone}
	if err := h.app.Store.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	add := func(kind, agent, text string) {
		t.Helper()
		ev := store.Event{ThreadID: id, TurnID: turn.ID, Kind: kind, AgentID: agent, Text: text}
		if err := h.app.Store.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
	}
	add("user_message", "manager", "第一条")
	add("reasoning", "manager", "private deliberation")
	add("tool_result", "manager", "private workspace")
	add("agent_message", "worker", "private work")
	add("agent_message", "manager", "## 已完成\n\n正文")
	add("done", "manager", "## 已完成\n\n正文")
	view := h.json("GET", base+"/export", nil, 200)
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), turn.ID) || len(view["messages"].([]any)) != 2 {
		t.Fatalf("unsafe preview %s", raw)
	}
	req := map[string]any{"revision": view["revision"], "indices": []int{1}, "format": "markdown", "locale": "zh"}
	for _, f := range []string{"markdown", "pdf"} {
		req["format"] = f
		resp := h.do("POST", base+"/export", req)
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("file %s: %d %v %v", f, resp.StatusCode, resp.Header, err)
		}
		if f == "pdf" && (!strings.HasPrefix(string(b), "%PDF-") || resp.Header.Get("Content-Type") != "application/pdf") {
			t.Fatal("invalid PDF")
		}
		if f == "markdown" && (!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/markdown") || !strings.Contains(string(b), "## 已完成\n\n正文") || strings.Contains(string(b), "第一条") || strings.Contains(string(b), "private")) {
			t.Fatalf("unexpected Markdown %q", b)
		}
	}
	for _, indices := range [][]int{nil, {}, {-1}, {2}, {0, 0}, {1, 0}} {
		req["indices"] = indices
		h.json("POST", base+"/export", req, 400)
	}
	req["indices"] = []int{0, 1}
	req["format"] = "html"
	h.json("POST", base+"/export", req, 400)
	req["format"] = "markdown"
	req["output"] = "/tmp/untrusted"
	h.json("POST", base+"/export", req, 400)
	delete(req, "output")
	add("agent_message", "manager", "later")
	if data := h.json("POST", base+"/export", req, 409); data["code"] != "export_changed" {
		t.Fatal(data)
	}
	h.json("GET", "/api/threads/missing/export", nil, http.StatusNotFound)
	add("agent_message", "manager", strings.Repeat("x\n", 42000))
	current := h.json("GET", base+"/export", nil, 200)
	req["format"], req["revision"], req["indices"] = "pdf", current["revision"], []int{3}
	if data := h.json("POST", base+"/export", req, 413); data["code"] != "export_too_large" {
		t.Fatal("oversized PDF lost its refusal")
	}
}
