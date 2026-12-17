package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestConversationFileUsesOnlyTheNativeChoiceAndAcknowledgesTheWrite(t *testing.T) {
	window := &directoryRecordingWindow{}
	original := saveFileDialog
	t.Cleanup(func() { saveFileDialog = original })
	calls := 0
	var path string
	var failure error
	var name string
	saveFileDialog = func(opts *application.SaveFileDialogOptions) (string, error) {
		calls++
		if opts.Window != window || opts.Directory != "" || opts.Filename != name || len(opts.Filters) != 1 || opts.Filters[0].Pattern != "*"+filepath.Ext(name) {
			t.Fatalf("unsafe save options: %+v", opts)
		}
		return path, failure
	}
	handler := appOptions(Options{URL: directoryTestURL}).RawMessageHandler
	send := func(filename string, data []byte, origin *application.OriginInfo) string {
		window.script = ""
		name = filename
		wire, err := json.Marshal(map[string]any{"type": "zwai:conversation-file", "requestId": "r1", "filename": filename, "data": data, "title": "保存对话", "buttonText": "保存"})
		if err != nil {
			t.Fatal(err)
		}
		handler(window, string(wire), origin)
		return window.script
	}
	root := t.TempDir()
	valid := directoryTestOrigin()
	if runtime.GOOS == "darwin" {
		if got := send("child.md", []byte("# test"), &application.OriginInfo{Origin: directoryTestURL, TopOrigin: directoryTestURL}); got != "" || calls != 0 {
			t.Errorf("a subframe accessed the save dialog: %s", got)
		}
	}
	for _, origin := range []*application.OriginInfo{nil, {Origin: "https://wrong.invalid", IsMainFrame: true}, {Origin: directoryTestURL, TopOrigin: "https://wrong.invalid", IsMainFrame: true}} {
		if reply := send("document.md", []byte("# markdown"), origin); reply != "" {
			t.Fatal("receipt exposed to unrelated frame")
		}
	}
	for _, name := range []string{"../out.md", "file.exe", "/tmp/x.pdf", "a\\b.md", "bad:stream.md", "bad.pdf", "bad.md"} {
		send(name, []byte("wrong content"), valid)
	}
	if calls != 0 {
		t.Fatal("invalid request opened a panel")
	}
	for _, file := range []struct{ name, body string }{{"总结.md", "# 导出测试\n\n正文"}, {"result.pdf", "%PDF-1.7\nsome text\n%%EOF\n"}} {
		path = filepath.Join(root, file.name)
		if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
			t.Fatal(err)
		}
		reply := send(file.name, []byte(file.body), valid)
		if !strings.Contains(reply, `"saved":true`) || !strings.Contains(reply, `window.location.origin===`) || !strings.Contains(reply, `"requestId":"r1"`) || strings.Contains(reply, path) {
			t.Fatal("invalid save receipt", reply)
		}
		content, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(content, []byte(file.body)) {
			t.Fatal("wrong output", err)
		}
	}
	path = ""
	if reply := send("cancel.md", []byte("# test"), valid); !strings.Contains(reply, `"saved":false`) || strings.Contains(reply, `"failed":true`) {
		t.Fatal("cancelled as failure", reply)
	}
	target := filepath.Join(root, "original.md")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "folder.md")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"x.md", filepath.Join(root, "bad.pdf"), link, dir, filepath.Join(root, "missing", "out.md")} {
		path = bad
		if reply := send("report.md", []byte("# body"), valid); !strings.Contains(reply, `"failed":true`) || strings.Contains(reply, bad) {
			t.Fatal("unsafe output accepted", reply)
		}
	}
	failure = errors.New("private path or system failure")
	if reply := send("x.md", []byte("# ok"), valid); !strings.Contains(reply, `"failed":true`) || strings.Contains(reply, "private") {
		t.Fatal("panel error leaked", reply)
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "keep" {
		t.Fatal("followed symlink")
	}
}

func TestConversationFileIgnoresOtherNativeMessages(t *testing.T) {
	window := &directoryRecordingWindow{}
	handler := appOptions(Options{URL: directoryTestURL}).RawMessageHandler
	original := saveFileDialog
	t.Cleanup(func() { saveFileDialog = original })
	saveFileDialog = func(opts *application.SaveFileDialogOptions) (string, error) {
		if opts.Title != "zwai:conversation-file" {
			t.Fatal("backup title corrupted")
		}
		return "", nil // cancel a valid backup save
	}
	for _, ignored := range []string{`{"type":"other"}`, `{"type":"zwai:conversation-file","filename":"no-receipt.md","data":"IyB0ZXN0"}`} {
		handler(window, ignored, directoryTestOrigin())
		if window.script != "" {
			t.Fatal("unexpected receipt for an invalid request")
		}
	}
	message := backupFileMessage(t, backupFileRequest{Type: "zwai:backup-file", RequestID: "other", Action: "save", Title: "zwai:conversation-file"})
	handler(window, message, directoryTestOrigin())
	if got := backupFileReply(t, window.script); got.RequestID != "other" {
		t.Fatal("a title must not route a message to the export bridge")
	}
}
