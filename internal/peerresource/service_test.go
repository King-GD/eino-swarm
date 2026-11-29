package peerresource_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
	"github.com/LubyRuffy/eino-swarm/internal/peerresource"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func openService(t *testing.T, dataDir string) (*app.App, *peerresource.Service) {
	t.Helper()
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	a, err := app.New(app.Options{DataDir: dataDir, Mock: true, NoAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Config.Update(func(c *config.Config) error {
		c.Product.Mode = config.ProductModeLocal
		return nil
	}); err != nil {
		a.Shutdown(context.Background())
		t.Fatal(err)
	}
	return a, peerresource.New(a.Engine)
}

func request[T any](t *testing.T, svc *peerresource.Service, src, op string, in any) T {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Handle(t.Context(), src, op, raw)
	if err != nil {
		t.Fatalf("%s %s: %v", op, raw, err)
	}
	wire, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(wire, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func requireErr(t *testing.T, svc *peerresource.Service, src, op, raw string, cause error) {
	t.Helper()
	if _, err := svc.Handle(t.Context(), src, op, json.RawMessage(raw)); !errors.Is(err, cause) {
		t.Fatalf("%s %s: got %v, want %v", op, raw, err, cause)
	}
}

type testTaskPage struct {
	Tasks []struct {
		ID       string
		Archived bool
		Title    string
		Status   string
	}
	NextCursor string `json:"next_cursor"`
}

func TestPeerDirectoryFiltersArchiveBeforePagingAndSurvivesBoundaryRemoval(t *testing.T) {
	a, svc := openService(t, t.TempDir())
	t.Cleanup(func() { a.Shutdown(context.Background()) })
	ps := []store.Project{{ID: "p1", Name: "Shared document", SystemPrompt: "private configuration"}, {ID: "p2", Name: "Another project"}}
	for i := range ps {
		if err := a.Store.CreateProject(&ps[i]); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Now().UTC()
	for index, row := range []*store.Thread{
		{ID: "arch-1", Title: "Archived first", ProjectID: "p1", Archived: true},
		{ID: "arch-2", Title: "Archived second", ProjectID: "p1", Archived: true},
		{ID: "live", Title: "Current", ProjectID: "p1"},
		{ID: "other", Title: "Other project", ProjectID: "p2", Archived: true},
	} {
		if err := a.Store.CreateThread(row); err != nil {
			t.Fatal(err)
		}
		if err := a.Store.UpdateThread(row.ID, map[string]any{"last_active_at": when.Add(-time.Duration(index) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	projects := request[struct {
		Projects   []map[string]string
		NextCursor string `json:"next_cursor"`
	}](t, svc, "peer-a", "projects", map[string]any{"limit": 1})
	if len(projects.Projects) != 1 || projects.NextCursor != "p1" || len(projects.Projects[0]) != 2 ||
		projects.Projects[0]["name"] != "Shared document" {
		t.Fatalf("unexpected project projection: %+v", projects)
	}
	finished := &store.Turn{ThreadID: "arch-2", UserText: "Finished evidence"}
	if err := a.Store.CreateTurn(finished); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.FinishTurn(finished.ID, store.TurnDone, "Result", ""); err != nil {
		t.Fatal(err)
	}
	completed := request[testTaskPage](t, svc, "peer-a", "tasks", map[string]any{"project_id": "p1", "archive": "archived", "status": "done", "limit": 1})
	if len(completed.Tasks) != 1 || completed.Tasks[0].ID != "arch-2" || completed.Tasks[0].Status != "done" || completed.NextCursor != "" {
		t.Fatalf("completed filter was not applied before paging: %+v", completed)
	}
	p := request[testTaskPage](t, svc, "peer-a", "tasks", map[string]any{"project_id": "p1", "archive": "archived", "query": "aRCHIVED", "limit": 1})
	badCursor, _ := json.Marshal(map[string]any{"project_id": "p1", "archive": "archived", "query": "second", "cursor": p.NextCursor})
	requireErr(t, svc, "peer-a", "tasks", string(badCursor), peerresource.ErrBadRequest)
	if len(p.Tasks) != 1 || p.Tasks[0].ID != "arch-1" || !p.Tasks[0].Archived || p.NextCursor == "" {
		t.Fatalf("unexpected archive page: %+v", p)
	}
	if err := a.Engine.DeleteThread("arch-1"); err != nil {
		t.Fatal(err)
	}
	after := map[string]any{"project_id": "p1", "archive": "archived", "query": "aRCHIVED", "cursor": p.NextCursor}
	p = request[testTaskPage](t, svc, "peer-a", "tasks", after)
	if len(p.Tasks) != 1 || p.Tasks[0].ID != "arch-2" || p.NextCursor != "" {
		t.Fatalf("archive page restarted or skipped an entry: %+v", p)
	}
	raw, _ := json.Marshal(after)
	requireErr(t, svc, "peer-b", "tasks", string(raw), peerresource.ErrBadRequest)
	live := request[testTaskPage](t, svc, "peer-a", "tasks", map[string]any{"project_id": "p1"})
	if len(live.Tasks) != 1 || live.Tasks[0].ID != "live" {
		t.Fatalf("unexpected current page: %+v", live)
	}
	literal := request[testTaskPage](t, svc, "peer-a", "tasks", map[string]any{"project_id": "p1", "archive": "all", "query": "%"})
	if len(literal.Tasks) != 0 {
		t.Fatalf("title filter treated percent as wildcard: %+v", literal)
	}
}

type testHistoryPage struct {
	ThreadID   string `json:"thread_id"`
	NextBefore int64  `json:"next_before"`
	Events     []struct {
		ID           uint `json:"event_id"`
		Seq          int64
		Text         string
		ContentBytes int `json:"content_bytes"`
		NextOffset   int `json:"next_offset"`
	}
}

func TestPeerTaskContextResolvesExactProjectAndIncludesArchivedHistory(t *testing.T) {
	a, svc := openService(t, t.TempDir())
	t.Cleanup(func() { a.Shutdown(context.Background()) })
	for _, project := range []store.Project{
		{ID: "chosen", Name: "开发部署", SystemPrompt: "private configuration"},
		{ID: "other", Name: "开发部署历史"},
	} {
		if err := a.Store.CreateProject(&project); err != nil {
			t.Fatal(err)
		}
	}
	for _, thread := range []store.Thread{
		{ID: "source", ProjectID: "chosen", Title: "原始任务", Archived: true},
		{ID: "similar", ProjectID: "chosen", Title: "原始任务补充"},
		{ID: "foreign", ProjectID: "other", Title: "原始任务"},
		{ID: "current", ProjectID: "chosen", Title: "继续处理"},
	} {
		if err := a.Store.CreateThread(&thread); err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range []store.Event{
		{ThreadID: "source", Kind: "user_message", Text: "Exact source turn"},
		{ThreadID: "source", Kind: "engine_restart_checkpoint", Text: "private checkpoint"},
		{ThreadID: "foreign", Kind: "user_message", Text: "Wrong project"},
	} {
		if err := a.Store.AppendEvent(&event); err != nil {
			t.Fatal(err)
		}
	}
	type taskContext struct {
		Project struct{ ID, Name string }
		Task    struct {
			ID        string
			ProjectID string `json:"project_id"`
			Archived  bool
		}
		History testHistoryPage
	}
	params := map[string]string{"project_name": "开发部署", "task_title": "原始任务"}
	got := request[taskContext](t, svc, "peer-a", "task_context", params)
	if got.Project.ID != "chosen" || got.Task.ID != "source" || got.Task.ProjectID != "chosen" || !got.Task.Archived ||
		got.History.ThreadID != "source" || len(got.History.Events) != 1 || got.History.Events[0].Text != "Exact source turn" {
		t.Fatalf("unexpected source context: %+v", got)
	}
	current := request[taskContext](t, svc, "peer-a", "task_context", map[string]string{"project_name": "开发部署", "task_title": "继续处理"})
	if current.Task.ID != "current" || current.Task.Archived || current.History.ThreadID != "current" || len(current.History.Events) != 0 {
		t.Fatalf("active task context not found: %+v", current)
	}
	requireErr(t, svc, "peer-a", "task_context", `{"project_name":"开发部署","task_title":"不存在"}`, store.ErrNotFound)
	requireErr(t, svc, "peer-a", "task_context", `{"project_name":"开发","task_title":"原始任务"}`, store.ErrNotFound)
	requireErr(t, svc, "peer-a", "task_context", `{"project_name":"开发部署","task_title":""}`, peerresource.ErrBadRequest)
	if err := a.Store.CreateThread(&store.Thread{ID: "duplicate", ProjectID: "chosen", Title: "原始任务"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(params)
	if _, err := svc.Handle(t.Context(), "peer-a", "task_context", raw); err == nil || !strings.Contains(err.Error(), "more than one task") {
		t.Fatalf("same-name task silently selected: %v", err)
	}
	if err := a.Store.CreateProject(&store.Project{ID: "another", Name: "开发部署"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Handle(t.Context(), "peer-a", "task_context", raw); err == nil || !strings.Contains(err.Error(), "more than one project") {
		t.Fatalf("same-name project silently selected: %v", err)
	}
}

func TestPeerHistoryReturnsVisibleArchiveTextAndPagesExactUTF8(t *testing.T) {
	a, svc := openService(t, t.TempDir())
	t.Cleanup(func() { a.Shutdown(context.Background()) })
	th := &store.Thread{ID: "archive", Title: "Archived source", Archived: true}
	if err := a.Store.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("去年🗂️", 2000)
	rows := []store.Event{
		{ThreadID: th.ID, Kind: "user_message", Text: "Older request"},
		{ThreadID: th.ID, Kind: "engine_restart_checkpoint", Text: "private checkpoint"},
		{ThreadID: th.ID, Kind: "agent_message", AgentID: "worker-1", Text: "worker internal text"},
		{ThreadID: th.ID, Kind: "agent_message", Text: text},
	}
	for i := range rows {
		if err := a.Store.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	p := request[testHistoryPage](t, svc, "peer-a", "history", map[string]any{"thread_id": th.ID, "limit": 1})
	if p.ThreadID != th.ID || len(p.Events) != 1 || p.NextBefore != rows[3].Seq || p.Events[0].ContentBytes != len(text) ||
		p.Events[0].NextOffset == 0 || !strings.HasPrefix(text, p.Events[0].Text) {
		t.Fatalf("bad history page: %+v", p)
	}
	older := request[testHistoryPage](t, svc, "peer-a", "history", map[string]any{"thread_id": th.ID, "before": p.NextBefore})
	if len(older.Events) != 1 || older.Events[0].Text != "Older request" || older.NextBefore != 0 {
		t.Fatalf("unexpected older history: %+v", older)
	}
	event := p.Events[0]
	got := event.Text
	for event.NextOffset != 0 {
		chunk := request[testHistoryPage](t, svc, "peer-a", "history", map[string]any{
			"thread_id": th.ID, "event_id": event.ID, "seq": event.Seq, "offset": event.NextOffset,
		})
		if len(chunk.Events) != 1 || (chunk.Events[0].NextOffset != 0 && chunk.Events[0].NextOffset <= event.NextOffset) {
			t.Fatalf("chunk made no progress or disappeared: %+v", chunk)
		}
		event = chunk.Events[0]
		got += event.Text
	}
	if got != text {
		t.Fatalf("reconstructed UTF8 differs, got %d bytes want %d", len(got), len(text))
	}
	private, _ := json.Marshal(map[string]any{"thread_id": th.ID, "seq": rows[1].Seq, "event_id": rows[1].ID})
	requireErr(t, svc, "peer-a", "history", string(private), store.ErrNotFound)
}

type testReceipt struct {
	ID       string
	Status   string
	ThreadID string `json:"thread_id"`
	TurnID   string `json:"turn_id"`
}

func TestPeerMessagesNeverStartWorkAndDeletedPayloadStaysGoneAfterRestart(t *testing.T) {
	dir := t.TempDir()
	a, svc := openService(t, dir)
	th := &store.Thread{ID: "target", Title: "Local task"}
	if err := a.Store.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	raw := map[string]string{"id": "message-1", "thread_id": th.ID, "source_thread_id": "sending-task", "text": "/goal do not run this message"}
	r := request[testReceipt](t, svc, "peer-a", "message", raw)
	if r.Status != "stored" || r.ThreadID != th.ID {
		t.Fatalf("unexpected message receipt: %+v", r)
	}
	if rows, err := a.Store.ListTurns(th.ID); err != nil || len(rows) != 0 {
		t.Fatalf("peer message started work: %+v %v", rows, err)
	}
	got, err := a.Store.ListPeerTaskMessages(t.Context(), th.ID, 0, 2)
	if err != nil || len(got) != 1 || got[0].Cursor == 0 || got[0].SourceThreadID != "sending-task" || got[0].SourceDevice != "peer-a" {
		t.Fatalf("target-scoped worker inbox lost the sender: %+v %v", got, err)
	}
	next, err := a.Store.ListPeerTaskMessages(t.Context(), th.ID, got[0].Cursor, 2)
	if err != nil || len(next) != 0 {
		t.Fatalf("worker inbox cursor duplicated the message: %+v %v", next, err)
	}
	if err := a.Engine.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	a.Shutdown(context.Background())
	b, svc := openService(t, dir)
	t.Cleanup(func() { b.Shutdown(context.Background()) })
	retry, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	requireErr(t, svc, "peer-a", "message", string(retry), store.ErrNotFound)
	requireErr(t, svc, "peer-a", "message", `{"id":"message-1","thread_id":"target","text":"substitute"}`, store.ErrNotFound)
	requireErr(t, svc, "peer-b", "message", `{"id":"message-1","thread_id":"target","text":"new"}`, store.ErrNotFound)
	rows, err := svc.Inbox(t.Context())
	if err != nil || len(rows) != 0 {
		t.Fatalf("deleted text remains in peer inbox: %+v %v", rows, err)
	}
}

func TestPeerDelegationStartsOneOrdinaryTurnAndRetainsReceiptOnRestart(t *testing.T) {
	dir := t.TempDir()
	a, svc := openService(t, dir)
	input := `{"id":"same-request","title":"Delegated brief","text":"/goal Compare two approaches","source_thread_id":"source-other-host"}`
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			_, err := svc.Handle(t.Context(), "peer-a", "delegate", json.RawMessage(input))
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	r := request[testReceipt](t, svc, "peer-a", "delegation", map[string]string{"id": "same-request"})
	if r.ThreadID == "" || r.TurnID == "" || (r.Status != "running" && r.Status != "completed") {
		t.Fatalf("missing durable start receipt: %+v", r)
	}
	rows, err := a.Store.ListThreads(true, "")
	if err != nil || len(rows) != 1 || rows[0].Goal != "" || rows[0].PlanMode {
		t.Fatalf("duplicate task or command dispatch: %+v %v", rows, err)
	}
	turns, err := a.Store.ListTurns(r.ThreadID)
	if err != nil || len(turns) != 1 || turns[0].ID != r.TurnID || turns[0].UserText != "/goal Compare two approaches" {
		t.Fatalf("did not create one plain turn: %+v %v", turns, err)
	}
	msgs, err := a.Store.ListMessages(r.ThreadID)
	if err != nil || len(msgs) == 0 || msgs[0].Content != turns[0].UserText {
		t.Fatalf("initial input was not committed with the turn: %+v %v", msgs, err)
	}
	requireErr(t, svc, "peer-b", "delegation", `{"id":"same-request"}`, store.ErrNotFound)
	requireErr(t, svc, "peer-a", "delegate", `{"id":"same-request","title":"Delegated brief","text":"substitute"}`, store.ErrPeerConflict)
	a.Shutdown(context.Background())
	b, svc := openService(t, dir)
	t.Cleanup(func() { b.Shutdown(context.Background()) })
	gotAny, err := svc.Handle(t.Context(), "peer-a", "delegate", json.RawMessage(input))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(gotAny)
	var got testReceipt
	if err := json.Unmarshal(raw, &got); err != nil || got.ThreadID != r.ThreadID || got.TurnID != r.TurnID {
		t.Fatalf("restart created a different task: %s", raw)
	}
	rows, err = b.Store.ListThreads(true, "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("restart duplicated task: %+v %v", rows, err)
	}
}

func TestPeerDelegationVerifiesAttachmentBeforeCreatingATaskAndBindsOriginalBytes(t *testing.T) {
	a, svc := openService(t, t.TempDir())
	t.Cleanup(func() { a.Shutdown(context.Background()) })
	original := []byte{0, 12, 198, 214, 20}
	digest := sha256.Sum256(original)
	transferID := sha256.Sum256([]byte("transfer fixture"))
	ref := store.PeerAttachment{
		ID: hex.EncodeToString(transferID[:]), Name: "summary.bin", Path: "received-summary.bin",
		Size: int64(len(original)), SHA256: hex.EncodeToString(digest[:]),
	}
	body := map[string]any{
		"id": "delegate-files", "title": "Check attachment", "text": "Read the selected file",
		"attachments": []store.PeerAttachment{ref},
	}
	bytesInInbox := []byte("bad!!")
	openCount := 0
	svc.SetAttachmentOpener(func(_ context.Context, source string, got store.PeerAttachment) (io.ReadCloser, error) {
		openCount++
		if source != "peer-a" || got != ref {
			t.Fatalf("attachment lost authenticated source or descriptor: %q %+v", source, got)
		}
		return io.NopCloser(bytes.NewReader(bytesInInbox)), nil
	})
	wire, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	requireErr(t, svc, "peer-a", "delegate", string(wire), engine.ErrPeerAttachment)
	threads, err := a.Store.ListThreads(true, "")
	if err != nil || len(threads) != 0 {
		t.Fatalf("invalid attachment created a visible task: %+v %v", threads, err)
	}
	bytesInInbox = original
	accepted := request[testReceipt](t, svc, "peer-a", "delegate", body)
	dup := request[testReceipt](t, svc, "peer-a", "delegate", body)
	if accepted.ThreadID == "" || accepted.TurnID == "" || accepted.ThreadID != dup.ThreadID ||
		accepted.TurnID != dup.TurnID || openCount != 2 {
		t.Fatalf("did not admit exactly one verified file task: %+v %+v opened=%d", accepted, dup, openCount)
	}
	files, err := a.Store.ListAttachments(accepted.ThreadID)
	if err != nil || len(files) != 1 || files[0].TurnID != accepted.TurnID || files[0].Name != ref.Name {
		t.Fatalf("attachment wasn't bound to the new turn: %+v %v", files, err)
	}
	file, err := a.Engine.OpenWorkspaceFile(accepted.ThreadID, files[0].RelPath)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	if err := errors.Join(err, file.Close()); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("wrong attachment bytes: %v %v", got, err)
	}
	turn, err := a.Store.GetTurn(accepted.TurnID)
	if err != nil || !strings.Contains(turn.UserText, files[0].RelPath) {
		t.Fatalf("model input doesn't name the file it received: %+v %v", turn, err)
	}
}

func TestPeerDelegationCannotClaimAnUploadFromAnotherDevice(t *testing.T) {
	a, svc := openService(t, t.TempDir())
	t.Cleanup(func() { a.Shutdown(context.Background()) })
	files := peerfiles.New(a.Engine)
	svc.SetAttachmentOpener(files.OpenReceived)
	const sender = "e46a0902caf349af9c53be3d90c89521"
	const other = "9e6bd3ed298b4aa285888f2f5315e41c"

	content := []byte("received over the file service")
	hash := sha256.Sum256(content)
	offer := peerfiles.Transfer{Name: "input.txt", Size: int64(len(content)), SHA256: hex.EncodeToString(hash[:])}
	offer.ID = peerfiles.TransferID(offer.Name, offer.SHA256, offer.Size)
	send := func(op string, data any) peerfiles.Transfer {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		reply, handled, err := files.Handle(t.Context(), sender, op, body)
		if !handled || err != nil {
			t.Fatalf("file service %s: %v", op, err)
		}
		return reply.(peerfiles.Transfer)
	}
	send("file_offer", offer)
	received := send("file_put", peerfiles.Put{Transfer: offer, Data: content})
	if !received.Done || received.Path == "" {
		t.Fatalf("file did not reach receiver inbox: %+v", received)
	}
	in := map[string]any{
		"id": "share-task", "title": "Read input", "text": "Summarize the file", "attachments": []peerfiles.Transfer{received},
	}
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Handle(t.Context(), other, "delegate", body); err == nil {
		t.Fatal("another authenticated device used someone else's upload")
	}
	if threads, err := a.Store.ListThreads(true, ""); err != nil || len(threads) != 0 {
		t.Fatalf("source mismatch created an executable task: %+v %v", threads, err)
	}
	got := request[testReceipt](t, svc, sender, "delegate", in)
	if got.ThreadID == "" || got.TurnID == "" {
		t.Fatalf("the original source could not delegate its own file: %+v", got)
	}
}
