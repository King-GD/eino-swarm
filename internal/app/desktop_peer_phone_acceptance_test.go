package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
)

func TestDesktopPeerPhoneModelThroughGateway(t *testing.T) {
	f := os.Getenv("ZWAI_TEST_PEER_MOBILE_GATEWAY_FILE")
	if f == "" {
		t.Skip("set ZWAI_TEST_PEER_MOBILE_GATEWAY_FILE to an isolated desktop and mobile Gateway fixture")
	}
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var fixture peerGatewayFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	b := peerAcceptanceApp(t, fixture, "B")
	bThread, err := b.Engine.CreateThread("Previous desk work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	bTurn, err := b.Engine.StartTurn(bThread.ID, "The source context contains the confirmed baseline.")
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		t, err := b.Store.GetTurn(bTurn.ID)
		return err == nil && t.Status == store.TurnDone
	})
	if err := b.Engine.SetThreadArchived(bThread.ID, true); err != nil {
		t.Fatal(err)
	}
	content := []byte("This report belongs to the previous desktop session.\n")
	file, err := b.Engine.SaveUpload(bThread.ID, "baseline.txt", func(dest string) error {
		return os.WriteFile(dest, content, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	model := fixturePeerModel(t, fixture.Devices["B"].ID, bThread.ID, file.RelPath)
	defer model.Close()
	a := peerAcceptanceApp(t, fixture, "A", peerAppOptions{modelURL: model.URL, phone: true})
	aThread, err := a.Engine.CreateThread("Phone-directed work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		as, _ := a.Peers.Status(context.Background())
		return a.Remote.Status().Online && otherDeviceOnline(as, fixture.Devices["B"].ID)
	})
	phone, link := dialFixturePhone(t, fixture, fixture.Devices["A"].ID)
	defer phone.Close()
	sent := phonePeerRequest(t, link, remote.Request{ID: "p1", Op: remote.OpSend, ThreadID: aThread.ID, Text: "Use the other computer's archived task and its report. Prepare the next remote work request."})
	if !sent.OK {
		t.Fatalf("phone send failed: %s", sent.Code)
	}
	timeout := time.Now().Add(12 * time.Second)
	for {
		files, _ := a.Store.ListAttachments(aThread.ID)
		drafts, _ := a.Store.ListPeerDrafts(context.Background(), aThread.ID)
		turns, _ := a.Store.ListTurns(aThread.ID)
		state := a.Engine.Status(aThread.ID)
		if len(files) == 1 && len(drafts) == 1 && !state.Running {
			break
		}
		if time.Now().After(timeout) {
			events, _ := a.Store.ListEvents(aThread.ID, 0, 40)
			for _, event := range events {
				t.Logf("%s: %.360s", event.Kind, event.Text)
			}
			t.Fatalf("phone turn state %+v, turns=%d, files=%d, drafts=%d", state, len(turns), len(files), len(drafts))
		}
		time.Sleep(30 * time.Millisecond)
	}
	files, err := a.Store.ListAttachments(aThread.ID)
	if err != nil {
		t.Fatal(err)
	}
	filename, err := a.Engine.ResolveWorkspacePath(aThread.ID, files[0].RelPath)
	if err != nil {
		t.Fatal(err)
	}
	found, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(found, content) {
		t.Fatalf("phone-directed fetch lost original file bytes: %v", err)
	}

	drafts := phonePeerRequest(t, link, remote.Request{ID: "p2", Op: remote.OpPeerDrafts, ThreadID: aThread.ID})
	if !drafts.OK || len(drafts.PeerDrafts) != 1 || drafts.PeerDrafts[0].Text != "Review the previously retrieved material." {
		t.Fatalf("phone lost the exact proposed task: code=%s draft_count=%d", drafts.Code, len(drafts.PeerDrafts))
	}
	id := drafts.PeerDrafts[0].ID
	denied := phonePeerRequest(t, link, remote.Request{ID: "p3", Op: remote.OpPeerApprove, ThreadID: aThread.ID, PeerDraftID: id})
	if denied.OK || denied.Code != "confirmation_required" {
		t.Fatalf("unconfirmed phone command succeeded: %+v", denied)
	}
	if records, err := b.Store.ListPeerRecords(context.Background(), 10); err != nil || len(records) != 0 {
		t.Fatalf("an unconfirmed proposal reached B: %v, %d", err, len(records))
	}

	approved := phonePeerRequest(t, link, remote.Request{ID: "p4", Op: remote.OpPeerApprove, ThreadID: aThread.ID, PeerDraftID: id, PeerConfirmed: true})
	if !approved.OK || approved.PeerDraftID != id || len(approved.PeerReceipt) == 0 {
		t.Fatalf("approved phone command failed: %s", approved.Code)
	}
	retry := phonePeerRequest(t, link, remote.Request{ID: "p5", Op: remote.OpPeerApprove, ThreadID: aThread.ID, PeerDraftID: id, PeerConfirmed: true})
	var first, second struct {
		Turn string `json:"turn_id"`
	}
	_ = json.Unmarshal(approved.PeerReceipt, &first)
	_ = json.Unmarshal(retry.PeerReceipt, &second)
	if !retry.OK || first.Turn == "" || first != second {
		t.Fatalf("a repeated phone approval did not resolve the original execution: %s", retry.Code)
	}
}

func fixturePeerModel(t *testing.T, device, thread, path string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct{ Role, Content string } `json:"messages"`
			Tools    []json.RawMessage                `json:"tools"`
			Stream   bool                             `json:"stream"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid chat request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var tools []string
		for _, message := range request.Messages {
			if message.Role == "tool" {
				tools = append(tools, message.Content)
			}
		}
		hasPeer := false
		for _, spec := range request.Tools {
			hasPeer = hasPeer || bytes.Contains(spec, []byte(`"desktop_peer"`))
		}
		if !hasPeer {
			// Best-effort auxiliary calls do not execute desktop operations.
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"claims\":[]}"},"finish_reason":"stop"}]}`)
			return
		}
		invoke := func(op string, args map[string]string) map[string]any {
			inner, _ := json.Marshal(args)
			outer, _ := json.Marshal(map[string]string{"op": op, "device_id": device, "arguments_json": string(inner)})
			return map[string]any{"role": "assistant", "tool_calls": []map[string]any{{
				"index": 0, "id": fmt.Sprintf("peer-%d", len(tools)), "type": "function",
				"function": map[string]string{"name": "desktop_peer", "arguments": string(outer)},
			}}}
		}
		var delta map[string]any
		finish := "tool_calls"
		switch len(tools) {
		case 0:
			delta = invoke("tasks", map[string]string{"archive": "archived", "query": "Previous desk work"})
		case 1:
			if !strings.Contains(tools[0], thread) || !strings.Contains(tools[0], `"archived":true`) {
				t.Error("model did not discover the exact archived B task")
			}
			delta = invoke("history", map[string]string{"thread_id": thread})
		case 2:
			if !strings.Contains(tools[1], "The source context contains the confirmed baseline.") {
				t.Error("model did not receive B's historical input")
			}
			delta = invoke("pull", map[string]string{"scope": "task", "thread_id": thread, "path": path})
		case 3:
			if !strings.Contains(tools[2], "baseline.txt") {
				t.Error("model did not receive the imported attachment reference")
			}
			delta = invoke("draft_delegate", map[string]string{"title": "Review earlier evidence", "text": "Review the previously retrieved material."})
		default:
			if !strings.Contains(tools[3], "confirmation_required") {
				t.Error("model did not receive a confirmation-required proposal")
			}
			delta, finish = map[string]any{"role": "assistant", "content": "The historical material is ready, and I saved a proposal for review."}, "stop"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{"id": "peer-model", "object": "chat.completion.chunk",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
}

func dialFixturePhone(t *testing.T, fixture peerGatewayFixture, target string) (*client.Conn, *client.Link) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, _ := json.Marshal(map[string]string{"device_pub": fixture.Mobile.Pub})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fixture.Origin+"/client/api/v1/link-hosts/"+target+"/connect", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+fixture.Mobile.Token)
	req.Header.Set("Content-Type", "application/json")
	httpResponse, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer httpResponse.Body.Close()
	var result struct {
		Data struct {
			Ticket  string `json:"ticket"`
			HostPub string `json:"host_pub"`
			Session string `json:"session_id"`
		}
	}
	if httpResponse.StatusCode != http.StatusOK || json.NewDecoder(httpResponse.Body).Decode(&result) != nil || result.Data.Ticket == "" {
		t.Fatalf("phone ticket request failed: HTTP %d", httpResponse.StatusCode)
	}
	private, err := base64.RawURLEncoding.DecodeString(fixture.Mobile.Private)
	if err != nil {
		t.Fatal("invalid mobile fixture key")
	}
	id, err := crypto.FromPrivate(private)
	if err != nil {
		t.Fatal(err)
	}
	hostPub, err := crypto.ParsePublic(result.Data.HostPub)
	if err != nil {
		t.Fatal(err)
	}
	session, err := hex.DecodeString(result.Data.Session)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := client.Dial(ctx, client.Config{HubURL: fixture.Origin, Identity: id, Token: result.Data.Ticket, DisableUDP: true})
	if err != nil {
		t.Fatal(err)
	}
	link, err := conn.OpenInitiator(ctx, hostPub, session)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	return conn, link
}

func phonePeerRequest(t *testing.T, link *client.Link, req remote.Request) remote.Response {
	t.Helper()
	req.V = remote.ProtocolV
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := link.Send(data); err != nil {
		t.Fatal(err)
	}
	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-timeout.C:
			t.Fatalf("phone RPC %s timed out", req.Op)
		case raw := <-link.Recv():
			var reply remote.Response
			if json.Unmarshal(raw, &reply) == nil && reply.ID == req.ID {
				return reply
			}
		}
	}
}
