package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneCanListAndPreviewConversationFiles(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("outputs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	root := e.TaskFileDir(th.ID)
	if err := os.MkdirAll(filepath.Join(root, "reports"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "reports", "result.txt"), []byte("verified result"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().AddAttachment(&store.Attachment{ThreadID: th.ID, Name: "result.txt", RelPath: "reports/result.txt"}); err != nil {
		t.Fatal(err)
	}

	listed := Handle(e, config.RemoteConfig{}, Request{ID: "list", Op: "files", ThreadID: th.ID}, "relay", "session")
	if !listed.OK {
		t.Fatalf("phone cannot list conversation outputs: %+v", listed)
	}
	foundReports := false
	for _, file := range listed.Files {
		foundReports = foundReports || (file.Path == "reports" && file.Dir)
	}
	if len(listed.Files) != 4 || !foundReports {
		t.Fatalf("root listing = %+v", listed.Files)
	}
	nested := Handle(e, config.RemoteConfig{}, Request{ID: "nested", Op: "files", ThreadID: th.ID, Directory: "reports"}, "relay", "session")
	if !nested.OK || len(nested.Files) != 1 || nested.Files[0].Path != "reports/result.txt" || nested.Files[0].Dir || !nested.Files[0].Uploaded {
		t.Fatalf("directory listing = %+v", nested.Files)
	}
	found := Handle(e, config.RemoteConfig{}, Request{ID: "search", Op: "files", ThreadID: th.ID, Text: "result.txt"}, "relay", "session")
	if !found.OK || len(found.Files) != 1 || found.Files[0].Path != "reports/result.txt" {
		t.Fatalf("search = %+v", found.Files)
	}
	preview := Handle(e, config.RemoteConfig{}, Request{
		ID: "preview", Op: "file_chunk", ThreadID: th.ID, FilePath: "reports/result.txt",
	}, "relay", "session")
	if !preview.OK {
		t.Fatalf("phone cannot preview an output: %+v", preview)
	}
	chunk := preview.FileChunk
	if chunk == nil || chunk.Size != int64(len("verified result")) || chunk.More || chunk.MIME != "text/plain" || chunk.Modified == "" {
		t.Fatalf("bad preview metadata: %+v", chunk)
	}
	data, err := base64.StdEncoding.DecodeString(chunk.Data)
	if err != nil || string(data) != "verified result" {
		t.Fatalf("preview bytes = %q, %v", data, err)
	}
}

func TestPhoneProjectReadRejectsAReplacedRootAtTheSamePath(t *testing.T) {
	e := testEngine(t)
	parent := t.TempDir()
	selected := filepath.Join(parent, "project")
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	project, err := e.CreateProject("Phone project", "", selected, false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Scoped files", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	send := func(request Request) Response {
		request.ID, request.ThreadID, request.FileScope = "scoped", thread.ID, "project"
		return Handle(e, config.RemoteConfig{}, request, "relay", "session")
	}
	if err := os.WriteFile(filepath.Join(selected, "shared.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := send(Request{Op: OpFiles})
	if !list.OK || list.FileView == nil || len(list.Files) != 2 {
		t.Fatalf("project listing: %+v", list)
	}
	root := list.FileView.Root
	if result := send(Request{Op: OpFileChunk, FileRoot: root, FilePath: "shared.txt"}); !result.OK {
		t.Fatalf("valid scoped read failed: %+v", result)
	}
	if err := os.Rename(selected, filepath.Join(parent, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(selected, "shared.txt"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := send(Request{Op: OpFileChunk, FileRoot: root, FilePath: "shared.txt"}); result.OK || result.Code != "file_root_changed" || result.FileChunk != nil {
		t.Fatalf("stale project read was not rejected: %+v", result)
	}
}

func TestPhoneFileReadHandlesMissingWorkspaceAndUnknownType(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("outputs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	root := e.TaskFileDir(th.ID)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "artifact.unknown_extension_48"), []byte("plain output"), 0o600); err != nil {
		t.Fatal(err)
	}
	preview := Handle(e, config.RemoteConfig{}, Request{
		Op: OpFileChunk, ThreadID: th.ID, FilePath: "artifact.unknown_extension_48",
	}, "relay", "session")
	if !preview.OK || preview.FileChunk == nil || preview.FileChunk.MIME != "text/plain" {
		t.Fatalf("unknown extension should still preview ordinary text: %+v", preview)
	}
	if resp := Handle(e, config.RemoteConfig{}, Request{Op: OpFileChunk, ThreadID: "missing", FilePath: "artifact"}, "relay", "session"); resp.OK {
		t.Fatalf("missing conversation read succeeded: %+v", resp)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if resp := Handle(e, config.RemoteConfig{}, Request{Op: OpFileChunk, ThreadID: th.ID, FilePath: "artifact"}, "relay", "session"); resp.OK {
		t.Fatalf("missing workspace read succeeded: %+v", resp)
	}
	if err := os.WriteFile(root, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if resp := Handle(e, config.RemoteConfig{}, Request{Op: OpFiles, ThreadID: th.ID}, "relay", "session"); resp.OK {
		t.Fatalf("unusable workspace listing succeeded: %+v", resp)
	}
}

func TestPhoneFileChunksStayInsideFramesAndWorkspace(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("outputs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	root := e.TaskFileDir(th.ID)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	content := bytes.Repeat([]byte("x"), FileChunkRaw+9)
	if err := os.WriteFile(filepath.Join(root, "long.txt"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	first := Handle(e, config.RemoteConfig{}, Request{Op: OpFileChunk, ThreadID: th.ID, FilePath: "long.txt"}, "relay", "session")
	if !first.OK || first.FileChunk == nil || !first.FileChunk.More || first.FileChunk.NextOffset != FileChunkRaw {
		t.Fatalf("first chunk = %+v", first)
	}
	raw, err := json.Marshal(first)
	if err != nil || len(raw) > plaintextBudget() {
		t.Fatalf("file chunk exceeded sealed frame: %d, %v", len(raw), err)
	}
	second := Handle(e, config.RemoteConfig{}, Request{
		Op: OpFileChunk, ThreadID: th.ID, FilePath: "long.txt", Before: first.FileChunk.NextOffset,
	}, "relay", "session")
	if !second.OK || second.FileChunk == nil || second.FileChunk.More || second.FileChunk.NextOffset != int64(len(content)) {
		t.Fatalf("last chunk = %+v", second)
	}
	if first.FileView == nil || first.FileView.Root == "" || first.FileChunk.Modified == "" || first.FileChunk.Modified != second.FileChunk.Modified {
		t.Fatal("stable file has no consistent identity")
	}
	name := filepath.Join(root, "long.txt")
	if err := os.WriteFile(name, bytes.Repeat([]byte("y"), len(content)), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := time.Unix(1700000000, 0)
	if err := os.Chtimes(name, changed, changed); err != nil {
		t.Fatal(err)
	}
	replacement := Handle(e, config.RemoteConfig{}, Request{
		Op: OpFileChunk, ThreadID: th.ID, FileRoot: first.FileView.Root, FilePath: "long.txt", Before: first.FileChunk.NextOffset,
	}, "relay", "session")
	if !replacement.OK || replacement.FileChunk == nil || replacement.FileChunk.Modified == first.FileChunk.Modified || replacement.FileChunk.Size != first.FileChunk.Size || replacement.FileChunk.Data != base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("y"), 9)) {
		t.Fatal("same-size edit was not visible to the phone")
	}
	for _, req := range []Request{
		{Op: OpFileChunk, ThreadID: th.ID, FilePath: "../outside.txt"},
		{Op: OpFileChunk, ThreadID: th.ID, FilePath: "long.txt", Before: -1},
		{Op: OpFileChunk, ThreadID: th.ID, FilePath: "long.txt", Before: int64(len(content)) + 1},
		{Op: OpFileChunk, ThreadID: th.ID, FilePath: "missing.txt"},
		{Op: OpFiles, ThreadID: th.ID, Cursor: "bad"},
		{Op: OpFiles, ThreadID: "missing"},
	} {
		resp := Handle(e, config.RemoteConfig{}, req, "relay", "session")
		if resp.OK {
			t.Fatalf("unsafe file request accepted: %+v", req)
		}
	}
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err == nil {
		resp := Handle(e, config.RemoteConfig{}, Request{
			Op: OpFileChunk, ThreadID: th.ID, FilePath: "escape.txt",
		}, "relay", "session")
		if resp.OK {
			t.Fatal("workspace symlink escaped to a host file")
		}
	}
}

func TestPhoneFileListingPagesBeforeTheSealedFrameCap(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("outputs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	root := e.WorkspaceDir(th.ID)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 700; i++ {
		name := "report-" + strconv.Itoa(i) + "-long-descriptive-artifact-name.txt"
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cursor := ""
	seen := map[string]bool{}
	for {
		resp := Handle(e, config.RemoteConfig{}, Request{Op: OpFiles, ThreadID: th.ID, Directory: "work", Cursor: cursor}, "relay", "session")
		if !resp.OK || len(resp.Files) == 0 {
			t.Fatalf("file page failed: %+v", resp)
		}
		raw, err := json.Marshal(resp)
		if err != nil || len(raw) > plaintextBudget() {
			t.Fatalf("file page exceeded sealed frame: %d, %v", len(raw), err)
		}
		for _, file := range resp.Files {
			if seen[file.Path] {
				t.Fatalf("repeated file %s", file.Path)
			}
			seen[file.Path] = true
		}
		if !resp.More {
			break
		}
		cursor = resp.Next
	}
	if len(seen) != 700 {
		t.Fatalf("paged listing omitted outputs: %d of 700", len(seen))
	}
}
