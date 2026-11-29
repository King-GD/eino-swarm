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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
)

const (
	peerSourceProject = "Release readiness"
	peerSourceTitle   = "Previous desk work"
	peerSourceHistory = "The source context contains the confirmed baseline."
	peerSourceName    = "baseline.txt"
	peerSourceBytes   = "This report belongs to the previous desktop session.\n"
	peerResultName    = "continuation.txt"
	peerResultPath    = "results/" + peerResultName
	peerResultAnswer  = "I continued the earlier work here and saved results/continuation.txt."
	nativePeerPrompt  = "Continue desktop B's archived task Previous desk work from its Release readiness project here on A. Use the earlier findings and the original baseline file, and save a local continuation note."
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
	source := seedPeerContinuation(t, b)
	model := fixturePeerContinuationModel(t, fixture.Devices["B"].ID, source)
	defer model.Close()
	a := peerAcceptanceApp(t, fixture, "A", peerAppOptions{modelURL: model.URL, phone: true})
	local := seedLocalPeerConversation(t, a)
	awaitPeer(t, func() bool {
		status, _ := a.Peers.Status(t.Context())
		return a.Remote.Status().Online && otherDeviceOnline(status, fixture.Devices["B"].ID)
	})
	phone, link := dialFixturePhone(t, fixture, fixture.Devices["A"].ID)
	defer phone.Close()

	sent := phonePeerRequest(t, link, remote.Request{ID: "continue-local", Op: remote.OpSend, ThreadID: local.ID, Text: nativePeerPrompt})
	if !sent.OK {
		t.Fatalf("ordinary phone send failed: code=%s", sent.Code)
	}
	var evidence nativePeerStatus
	awaitPeer(t, func() bool {
		var err error
		evidence, err = peerNativeStatus(t.Context(), a, b, local.ID, source)
		if err != nil {
			t.Fatal(err)
		}
		return evidence.TurnStatus != "" && evidence.TurnStatus != store.TurnRunning && !a.Engine.Status(local.ID).Running
	})
	if evidence.TurnStatus != store.TurnDone || !evidence.PhoneInput || !evidence.AnsweredLocally ||
		!evidence.ProjectFound || !evidence.ArchiveFound || !evidence.HistoryRead || !evidence.SourceUnchanged || evidence.PeerWrites != 0 ||
		evidence.FileSHA256 != peerContentHash(peerSourceBytes) || evidence.ResultSHA256 != peerContentHash(continuationNote(peerSourceHistory, peerSourceBytes)) {
		t.Fatalf("A did not continue the exact B task locally: %+v", evidence)
	}
	if persisted, err := a.Store.GetThread(local.ID); err != nil || persisted.ProjectID != local.ProjectID {
		t.Fatalf("the completed turn left A's original task/project: found=%v err=%v", persisted != nil, err)
	}

	root := phonePeerRequest(t, link, remote.Request{ID: "outputs", Op: remote.OpFiles, ThreadID: local.ID, Directory: "results"})
	if !root.OK || root.FileView == nil || !slices.ContainsFunc(root.Files, func(file remote.FileView) bool { return file.Path == peerResultPath }) {
		t.Fatalf("normal phone Outputs did not list A's continuation: %s %+v", root.Code, root.Files)
	}
	read := phonePeerRequest(t, link, remote.Request{
		ID: "preview", Op: remote.OpFileChunk, ThreadID: local.ID, FilePath: peerResultPath, FileRoot: root.FileView.Root,
	})
	if !read.OK || read.FileChunk == nil || read.FileChunk.More {
		t.Fatalf("phone could not read the locally completed output: %s", read.Code)
	}
	body, err := base64.StdEncoding.DecodeString(read.FileChunk.Data)
	if err != nil || string(body) != continuationNote(peerSourceHistory, peerSourceBytes) {
		t.Fatalf("phone received the wrong continuation bytes: %q %v", body, err)
	}
}

type peerContinuationSource struct {
	project string
	thread  string
	file    string
	before  string
}

func seedPeerContinuation(t *testing.T, b *App) peerContinuationSource {
	t.Helper()
	project, err := b.Engine.CreateProject(peerSourceProject, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	distractor, err := b.Engine.CreateProject(peerSourceProject+" examples", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	distractorTask, err := b.Engine.CreateThread(peerSourceTitle, "", distractor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Engine.SetThreadArchived(distractorTask.ID, true); err != nil {
		t.Fatal(err)
	}
	task, err := b.Engine.CreateThread(peerSourceTitle, "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := b.Engine.StartTurn(task.ID, peerSourceHistory)
	if err != nil {
		t.Fatal(err)
	}
	awaitPeer(t, func() bool {
		current, err := b.Store.GetTurn(turn.ID)
		return err == nil && current.Status == store.TurnDone && !b.Engine.Status(task.ID).Running
	})
	if err := b.Engine.SetThreadArchived(task.ID, true); err != nil {
		t.Fatal(err)
	}
	file, err := b.Engine.SaveUpload(task.ID, peerSourceName, func(dest string) error {
		return os.WriteFile(dest, []byte(peerSourceBytes), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	source := peerContinuationSource{project: project.ID, thread: task.ID, file: file.RelPath}
	source.before, err = peerSourceChecksum(b, source)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func seedLocalPeerConversation(t *testing.T, a *App) *store.Thread {
	t.Helper()
	project, err := a.Engine.CreateProject("Local follow-up", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	task, err := a.Engine.CreateThread("Phone-directed work", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

type peerTakeoverReceipt struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Project    struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
	Task struct {
		ID        string `json:"id"`
		ProjectID string `json:"project_id"`
		Title     string `json:"title"`
		Archived  bool   `json:"archived"`
	} `json:"task"`
	History struct {
		ThreadID string                        `json:"thread_id"`
		Events   []struct{ Kind, Text string } `json:"events"`
	} `json:"history"`
}

func (r peerTakeoverReceipt) originalHistory() string {
	for _, event := range r.History.Events {
		if event.Kind == "user_message" && event.Text == peerSourceHistory {
			return event.Text
		}
	}
	return ""
}

func continuationNote(history, original string) string {
	return "Previous task: " + history + "\nBaseline: " + strings.TrimSpace(original) + "\n"
}

func fixturePeerContinuationModel(t *testing.T, expectedDevice string, source peerContinuationSource) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct{ Role, Content string }           `json:"messages"`
			Tools    []struct{ Function struct{ Name string } } `json:"tools"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid chat request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		hasPeer := false
		for _, spec := range request.Tools {
			hasPeer = hasPeer || spec.Function.Name == "desktop_peer"
		}
		if !hasPeer {
			// Auxiliary model calls do not take part in the continuation.
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"claims\":[]}"},"finish_reason":"stop"}]}`)
			return
		}
		var toolResults []string
		humanPrompt := false
		for _, message := range request.Messages {
			if message.Role == "tool" {
				toolResults = append(toolResults, message.Content)
			}
			humanPrompt = humanPrompt || message.Role == "user" && strings.Contains(message.Content, nativePeerPrompt)
		}
		if !humanPrompt {
			t.Error("the continuation model did not receive the ordinary phone message")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		tool, arguments, err := nextPeerContinuationCall(toolResults, expectedDevice, source)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		finish := "stop"
		delta := map[string]any{"role": "assistant", "content": peerResultAnswer}
		if tool != "" {
			finish = "tool_calls"
			encoded, _ := json.Marshal(arguments)
			delta = map[string]any{"role": "assistant", "tool_calls": []map[string]any{{
				"index": 0, "id": fmt.Sprintf("continuation-%d", len(toolResults)), "type": "function",
				"function": map[string]string{"name": tool, "arguments": string(encoded)},
			}}}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		frame, _ := json.Marshal(map[string]any{"id": "continuation-model", "object": "chat.completion.chunk",
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", frame)
	}))
}

func nextPeerContinuationCall(results []string, expectedDevice string, source peerContinuationSource) (string, map[string]string, error) {
	if len(results) == 0 {
		return "desktop_peer", peerModelArgs("takeover", "", map[string]string{
			"device_name": "B", "project_name": peerSourceProject, "task_title": peerSourceTitle,
		}), nil
	}
	var selected peerTakeoverReceipt
	if json.Unmarshal([]byte(results[0]), &selected) != nil || selected.DeviceID != expectedDevice || selected.DeviceName != "B" ||
		selected.Project.ID != source.project || selected.Project.Name != peerSourceProject || selected.Task.ID != source.thread ||
		selected.Task.ProjectID != selected.Project.ID || selected.Task.Title != peerSourceTitle || !selected.Task.Archived ||
		selected.History.ThreadID != selected.Task.ID || selected.originalHistory() == "" {
		return "", nil, fmt.Errorf("takeover did not resolve the exact B project, archived task and history: %.512s", results[0])
	}

	target := map[string]string{"scope": "task", "thread_id": selected.Task.ID}
	switch len(results) {
	case 1:
		return "desktop_peer", peerModelArgs("files", selected.DeviceID, target), nil
	case 2:
		directory, err := peerModelEntry(results[1], "uploads", true)
		if err != nil {
			return "", nil, err
		}
		target["directory"] = directory.Path
		return "desktop_peer", peerModelArgs("files", selected.DeviceID, target), nil
	case 3:
		file, err := peerModelEntry(results[2], peerSourceName, false)
		if err != nil {
			return "", nil, err
		}
		if file.Path != source.file {
			return "", nil, fmt.Errorf("takeover listed a different task file: %q", file.Path)
		}
		target["path"] = file.Path
		return "desktop_peer", peerModelArgs("pull", selected.DeviceID, target), nil
	case 4:
		var fetched struct {
			Attachment store.Attachment `json:"attachment"`
			SHA256     string           `json:"sha256"`
		}
		if json.Unmarshal([]byte(results[3]), &fetched) != nil || fetched.Attachment.Name != peerSourceName ||
			fetched.Attachment.RelPath == "" || fetched.SHA256 != peerContentHash(peerSourceBytes) {
			return "", nil, fmt.Errorf("pull did not stage the original file on A: %.512s", results[3])
		}
		return "read", map[string]string{"file_path": "../" + fetched.Attachment.RelPath}, nil
	case 5:
		_, original, ok := strings.Cut(results[4], "\n1|")
		if !ok || strings.TrimSpace(original) != strings.TrimSpace(peerSourceBytes) {
			return "", nil, fmt.Errorf("A's local read did not receive the original bytes: %.512s", results[4])
		}
		return "write", map[string]string{
			"file_path": "../" + peerResultPath, "content": continuationNote(selected.originalHistory(), original),
		}, nil
	case 6:
		if !strings.HasPrefix(results[5], "Updated file ") || !strings.Contains(results[5], peerResultName) {
			return "", nil, fmt.Errorf("A's local write did not create the continuation: %.512s", results[5])
		}
		return "", nil, nil
	default:
		return "", nil, fmt.Errorf("unexpected continuation model step %d", len(results))
	}
}

func peerModelArgs(op, device string, arguments map[string]string) map[string]string {
	data, _ := json.Marshal(arguments)
	return map[string]string{"op": op, "device_id": device, "arguments_json": string(data)}
}

func peerModelEntry(result, name string, directory bool) (peerfiles.Entry, error) {
	var page peerfiles.Page
	if json.Unmarshal([]byte(result), &page) == nil {
		for _, file := range page.Files {
			if file.Name == name && file.Directory == directory && file.Path != "" {
				return file, nil
			}
		}
	}
	return peerfiles.Entry{}, fmt.Errorf("B's task files did not list %q: %.512s", name, result)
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
