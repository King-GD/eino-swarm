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
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/pairing"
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
	peerChildAnswer   = "The local continuation note is saved at results/continuation.txt."
	peerDelegation    = "Check the archived Previous desk work task in the Release readiness project on B. Use its findings and original baseline file to save a continuation note on A."
	nativePeerPrompt  = "Continue desktop B's archived task Previous desk work from its Release readiness project here on A. Use the earlier findings and the original baseline file, and save a local continuation note."
)

func TestDesktopPeerChildKeepsItsToolSurfaceOutOfTheManager(t *testing.T) {
	const localPrompt = "What is the current local task about?"
	const crossPrompt = "Check the prior release notes from the other computer."
	const brief = "Find the release notes on the authorized source computer."
	const childAnswer = "There are two prior release notes."
	const managerAnswer = "The other computer has two prior release notes."
	var childCalls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, ok := readPeerModelRequest(t, w, r)
		if !ok {
			return
		}
		if request.hasTool("desktop_peer") && !request.hasTool("spawn_agent") {
			if err := request.checkChildSurface(brief); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			childCalls.Add(1)
			writePeerModelTurn(w, request.Stream, "child", "", nil, childAnswer)
			return
		}
		if !request.hasTool("spawn_agent") {
			writePeerModelTurn(w, request.Stream, "aux", "", nil, `{"claims":[]}`)
			return
		}
		if err := request.checkManagerSurface(); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch users := request.contents("user"); {
		case slices.Contains(users, crossPrompt):
			results := request.contents("tool")
			if len(results) == 0 {
				writePeerModelTurn(w, request.Stream, "delegate", "continue_desktop_task", map[string]string{"request": brief}, "")
				return
			}
			// Graph citations can annotate this result at the model boundary.
			// Require exactly the child answer and, when present, one valid ref.
			if len(results) != 1 {
				t.Errorf("manager did not receive exactly one delegated result: %q", results)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var ref int64
			if results[0] != childAnswer {
				annotations, body, _ := strings.Cut(results[0], "\n\n")
				header, passage, _ := strings.Cut(annotations, "\n")
				_, err := fmt.Sscanf(header, "Graph source ref: %d", &ref)
				const passageHeader = "Graph source passages: "
				var choices []struct {
					Passage string `json:"passage"`
					Text    string `json:"text"`
				}
				validPassage := strings.HasPrefix(passage, passageHeader) &&
					json.Unmarshal([]byte(strings.TrimPrefix(passage, passageHeader)), &choices) == nil &&
					len(choices) == 1 && strings.HasPrefix(choices[0].Passage, fmt.Sprintf("%d:p_", ref)) &&
					choices[0].Text == childAnswer
				if err != nil || ref <= 0 || header != fmt.Sprintf("Graph source ref: %d", ref) ||
					body != childAnswer || (passage != "" && !validPassage) {
					t.Errorf("manager did not receive only the delegated child result: %q", results)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
			writePeerModelTurn(w, request.Stream, "manager", "", nil, managerAnswer)
		case slices.Contains(users, localPrompt):
			writePeerModelTurn(w, request.Stream, "local", "", nil, "A local answer.")
		default:
			t.Error("manager did not receive a normal conversation turn")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(model.Close)
	a := localPeerModelApp(t, model.URL)
	thread := seedLocalPeerConversation(t, a)
	run := func(prompt string) *store.Turn {
		t.Helper()
		turn, err := a.Engine.StartTurn(thread.ID, prompt)
		if err != nil {
			t.Fatal(err)
		}
		var saved *store.Turn
		awaitPeer(t, func() bool {
			saved, err = a.Store.GetTurn(turn.ID)
			return err == nil && saved.Status != store.TurnRunning && !a.Engine.Status(thread.ID).Running
		})
		if saved.Status != store.TurnDone {
			t.Fatalf("manager turn %s: %s", turn.ID, saved.Status)
		}
		return saved
	}

	run(localPrompt)
	if got := childCalls.Load(); got != 0 {
		t.Fatalf("ordinary local turn started %d cross-host agents", got)
	}
	cross := run(crossPrompt)
	if got := childCalls.Load(); got != 1 {
		t.Fatalf("cross-host turn started %d child model requests, want 1", got)
	}
	events, err := a.Store.ListEvents(thread.ID, 0, 120)
	if err != nil {
		t.Fatal(err)
	}
	var answer bool
	for _, event := range events {
		if event.TurnID == cross.ID && event.Kind == "agent_message" {
			if event.Text == childAnswer {
				t.Fatal("child result leaked into the public answer")
			}
			answer = answer || event.Text == managerAnswer
		}
	}
	if !answer {
		t.Fatal("manager did not publish its own answer after collection")
	}
}

func localPeerModelApp(t *testing.T, url string) *App {
	t.Helper()
	identity, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	fixture := peerGatewayFixture{
		Origin: url, Owner: "synthetic-owner",
		Devices: map[string]peerFixtureDevice{"A": {
			ID: "synthetic-device", Token: "synthetic-peer-token",
			HostPub: crypto.PublicBase64(identity.Public()), Private: base64.RawURLEncoding.EncodeToString(identity.Private()),
		}},
	}
	return peerAcceptanceApp(t, fixture, "A", peerAppOptions{modelURL: url})
}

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
		evidence, err = peerNativeStatus(t.Context(), a, b, local.ID, source, model)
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
	events, err := a.Store.ListEvents(local.ID, 0, 120)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.TurnID != evidence.TurnID {
			continue
		}
		for _, marker := range source.modelMarkers(fixture.Devices["B"].ID) {
			if strings.Contains(event.Text, marker) {
				t.Fatalf("raw peer evidence leaked into a public %s event", event.Kind)
			}
		}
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

func (s peerContinuationSource) modelMarkers(device string) []string {
	return []string{device, s.project, s.thread, s.file, peerSourceHistory, strings.TrimSpace(peerSourceBytes)}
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
	file, err := b.Engine.SaveUpload(task.ID, peerSourceName, func(dest io.Writer) error {
		_, err := io.WriteString(dest, peerSourceBytes)
		return err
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

type peerContinuationModel struct {
	*httptest.Server
	verifiedSource atomic.Bool
}

type peerModelTool struct {
	Function struct {
		Name, Description string
		Parameters        struct {
			Properties map[string]json.RawMessage
			Required   []string
		}
	}
}

type peerModelRequest struct {
	Stream   bool                             `json:"stream"`
	Messages []struct{ Role, Content string } `json:"messages"`
	Tools    []peerModelTool                  `json:"tools"`
}

func readPeerModelRequest(t *testing.T, w http.ResponseWriter, r *http.Request) (peerModelRequest, bool) {
	t.Helper()
	var request peerModelRequest
	// A loopback server can also be the synthetic account's inert origin.
	if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.NotFound(w, r)
		return request, false
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error("invalid chat request:", err)
		w.WriteHeader(http.StatusBadRequest)
		return request, false
	}
	return request, true
}

func (r peerModelRequest) hasTool(name string) bool {
	return slices.ContainsFunc(r.Tools, func(spec peerModelTool) bool {
		return spec.Function.Name == name
	})
}

func (r peerModelRequest) contents(role string) []string {
	var result []string
	for _, message := range r.Messages {
		if message.Role == role {
			result = append(result, message.Content)
		}
	}
	return result
}

func (r peerModelRequest) checkManagerSurface(sourceMarkers ...string) error {
	if r.hasTool("desktop_peer") || !r.hasTool("continue_desktop_task") {
		return fmt.Errorf("manager model did not receive only the compact cross-host entry: raw peer=%v delegated=%v", r.hasTool("desktop_peer"), r.hasTool("continue_desktop_task"))
	}
	for _, tool := range r.Tools {
		def := tool.Function
		if def.Name != "continue_desktop_task" {
			continue
		}
		if len(def.Parameters.Properties) != 1 || def.Parameters.Properties["request"] == nil ||
			!slices.Equal(def.Parameters.Required, []string{"request"}) {
			return fmt.Errorf("manager delegate schema should expose only a required request")
		}
	}
	for _, message := range r.Messages {
		for _, marker := range sourceMarkers {
			if marker != "" && strings.Contains(message.Content, marker) {
				return fmt.Errorf("remote source detail leaked into a manager %s message", message.Role)
			}
		}
	}
	return nil
}

func (r peerModelRequest) checkChildSurface(brief string) error {
	for _, name := range []string{"desktop_peer", "read", "write"} {
		if !r.hasTool(name) {
			return fmt.Errorf("the child model cannot use %q", name)
		}
	}
	for _, spec := range r.Tools {
		switch spec.Function.Name {
		case "desktop_peer":
			if !strings.Contains(spec.Function.Description, "pull") || !bytes.Contains(spec.Function.Parameters.Properties["op"], []byte("pull")) {
				return fmt.Errorf("the execution specialist lost the file import operation")
			}
		case "read", "write", "edit":
		default:
			return fmt.Errorf("unrelated tool %q was offered to the child model", spec.Function.Name)
		}
	}
	if users := r.contents("user"); !slices.Equal(users, []string{brief}) {
		return fmt.Errorf("the child did not get only the delegated brief, received %d user messages", len(users))
	}
	return nil
}

func fixturePeerContinuationModel(t *testing.T, expectedDevice string, source peerContinuationSource) *peerContinuationModel {
	t.Helper()
	model := &peerContinuationModel{}
	model.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, ok := readPeerModelRequest(t, w, r)
		if !ok {
			return
		}
		var tool string
		var args map[string]string
		var err error
		result := `{"claims":[]}`
		id := "auxiliary"
		toolResults := request.contents("tool")
		switch {
		case request.hasTool("spawn_agent"):
			id = "manager"
			result = peerResultAnswer
			err = request.checkManagerSurface(source.modelMarkers(expectedDevice)...)
			switch {
			case err != nil:
			case !slices.Contains(request.contents("user"), nativePeerPrompt):
				err = fmt.Errorf("manager did not receive the ordinary phone message")
			case len(toolResults) == 0:
				tool, args = "continue_desktop_task", map[string]string{"request": peerDelegation}
			case !slices.Equal(toolResults, []string{peerChildAnswer}):
				err = fmt.Errorf("manager did not receive just the child completion receipt")
			}
		case request.hasTool("desktop_peer"):
			id = "child"
			result = peerChildAnswer
			if err = request.checkChildSurface(peerDelegation); err == nil {
				tool, args, err = nextPeerContinuationCall(toolResults, expectedDevice, source)
			}
			if err == nil && len(toolResults) > 0 {
				model.verifiedSource.Store(true)
			}
		}
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writePeerModelTurn(w, request.Stream, fmt.Sprintf("%s-%d", id, len(toolResults)), tool, args, result)
	}))
	return model
}

func writePeerModelTurn(w http.ResponseWriter, stream bool, id, tool string, args map[string]string, result string) {
	finish := "stop"
	message := map[string]any{"role": "assistant", "content": result}
	if tool != "" {
		finish = "tool_calls"
		encoded, _ := json.Marshal(args)
		call := map[string]any{
			"id": id, "type": "function",
			"function": map[string]string{"name": tool, "arguments": string(encoded)},
		}
		if stream {
			call["index"] = 0
		}
		message = map[string]any{"role": "assistant", "tool_calls": []map[string]any{call}}
	}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "object": "chat.completion",
			"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}}})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	frame, _ := json.Marshal(map[string]any{"id": id, "object": "chat.completion.chunk",
		"choices": []any{map[string]any{"index": 0, "delta": message, "finish_reason": finish}}})
	_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", frame)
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
	link, err := pairing.OpenInitiator(ctx, conn, hostPub, session)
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
