package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestConversationShareUploadsOnlyTheConfirmedSelection(t *testing.T) {
	var posts, deletes atomic.Int32
	const secret = "fixture-private-bearer"
	const token = "7AaPpbpRl3Vn63QMlQZ8Kh2A09CAhmXk"
	const managementID = "31a55f9ae63de9a8dff0bb72e453400c"
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("private host session missing")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/client/desktop/v1/bootstrap":
			fmt.Fprintf(w, `{"data":{"user":{"id":"owner"},"host_id":"host","capabilities_url":"%s/client/models/v1/capabilities"}}`, "http://"+r.Host)
		case "/client/models/v1/capabilities":
			_, _ = io.WriteString(w, `{"data":{"version":1,"conversation_sharing":{"version":1,"manage_path":"/client/desktop/v1/shares","viewer_path":"/share"}}}`)
		case "/client/desktop/v1/shares":
			if r.Method == "GET" {
				_, _ = io.WriteString(w, `{"data":[]}`)
				return
			}
			posts.Add(1)
			raw, err := io.ReadAll(r.Body)
			var wire struct {
				Confirmed bool `json:"confirmed"`
				Days      int  `json:"expires_in_days"`
				Messages  []struct{ Role, Text string }
			}
			if err != nil || json.Unmarshal(raw, &wire) != nil || len(wire.Messages) != 1 || wire.Messages[0].Role != "assistant" || wire.Messages[0].Text != "selected" || !wire.Confirmed || wire.Days != 7 {
				t.Error("wrong gateway projection")
			}
			for _, excluded := range []string{secret, "private", "thread", "revision", "workspace", "turn_id", "indices"} {
				if strings.Contains(string(raw), excluded) {
					t.Error("extra data uploaded", excluded)
				}
			}
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"data":{"id":"%s","token":"%s","created_at":"2030-01-01T00:00:00Z","expires_at":"2030-01-08T00:00:00Z"}}`, managementID, token)
		case "/client/desktop/v1/shares/" + managementID:
			if r.Method != "DELETE" {
				t.Error("expected deletion")
			}
			deletes.Add(1)
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gw.Close()
	url := gw.URL
	h := newHarness(t)
	id := h.newThread()
	base := "/api/threads/" + id
	h.json("PATCH", base, map[string]any{"title": "private title"}, 200)
	turn := store.Turn{ThreadID: id, Status: store.TurnDone}
	if err := h.app.Store.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	add := func(kind, text string) {
		if err := h.app.Store.AppendEvent(&store.Event{ThreadID: id, TurnID: turn.ID, Kind: kind, AgentID: "manager", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	add("user_message", "private question")
	add("tool_result", "private tool receipt")
	add("agent_message", "selected")
	preview := h.json("GET", base+"/export", nil, 200)
	h.json("GET", "/api/conversation-shares", nil, 409)
	if err := h.app.Config.Update(func(c *config.Config) error {
		c.Remote.AuthMode = config.RemoteAuthAccount
		c.Remote.HubURL = url
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pending, err := h.app.Config.StageRemoteToken(secret, url, "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.app.Config.ActivateRemoteToken(pending, config.RemoteCredential{Origin: url, Token: secret, HostID: "host", UserID: "owner", Authorized: true}); err != nil {
		t.Fatal(err)
	}
	listing := h.json("GET", "/api/conversation-shares", nil, 200)
	scope, ok := listing["account"].(string)
	if !ok || len(scope) != 64 || listing["origin"] != url || strings.Contains(fmt.Sprint(listing), secret) {
		t.Fatal("wrong account binding")
	}
	request := map[string]any{"revision": preview["revision"], "account": scope, "indices": []int{1}, "hide_title": true, "expires_in_days": 7}
	path := base + "/shares"
	h.json("POST", path, request, 400)
	request["confirmed"] = true
	request["account"] = strings.Repeat("0", 64)
	h.json("POST", path, request, 409)
	request["account"] = scope
	request["messages"] = []any{}
	h.json("POST", path, request, 400)
	delete(request, "messages")
	request["expires_in_days"] = 0
	h.json("POST", path, request, 400)
	request["expires_in_days"] = 7
	wire, _ := json.Marshal(request)
	for _, raw := range []string{
		strings.Replace(string(wire), `"indices":[1]`, `"indices":[null]`, 1),
		strings.Replace(string(wire), `"confirmed":true`, `"confirmed":false,"confirmed":true`, 1),
		strings.Replace(string(wire), `"confirmed":true`, `"confirmed":false,"Confirmed":true`, 1),
		strings.Replace(string(wire), `"hide_title":true,`, "", 1),
		strings.Replace(string(wire), `"hide_title":true`, `"hide_title":null`, 1),
	} {
		resp, err := http.Post(h.srv.URL+path, "application/json", strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Error("ambiguous selection was not rejected", resp.StatusCode)
		}
	}
	if posts.Load() != 0 {
		t.Fatal("snapshot sent without valid consent")
	}
	result := h.json("POST", path, request, 201)
	if result["url"] != url+"/share#"+token || result["id"] != managementID || strings.Contains(fmt.Sprint(result), secret) {
		t.Fatal("incorrect link")
	}
	add("agent_message", "later private content")
	h.json("POST", path, request, 409)
	if posts.Load() != 1 {
		t.Fatal("changed snapshot was sent")
	}
	h.json("DELETE", "/api/conversation-shares/"+managementID, map[string]any{"account": scope}, 204)
	if deletes.Load() != 1 {
		t.Fatal("expected one revocation")
	}
}
