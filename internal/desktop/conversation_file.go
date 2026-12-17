package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type conversationFileRequest struct {
	Type       string `json:"type"`
	RequestID  string `json:"requestId"`
	Filename   string `json:"filename"`
	Title      string `json:"title"`
	ButtonText string `json:"buttonText"`
	Data       []byte `json:"data"`
}

// handleConversationFile consumes only this bridge's messages. Neither the
// renderer nor the HTTP API can nominate a destination on the local machine.
func handleConversationFile(expectedURL string, window application.Window, message string, origin *application.OriginInfo) bool {
	if !strings.Contains(message, `"zwai:conversation-file"`) {
		return false
	}
	// Wails supplies a frame flag on macOS. Linux and Windows leave it unset.
	if window == nil || origin == nil || (runtime.GOOS == "darwin" && !origin.IsMainFrame) ||
		!sameDirectoryOrigin(expectedURL, origin.Origin) ||
		(origin.TopOrigin != "" && !sameDirectoryOrigin(expectedURL, origin.TopOrigin)) {
		return true
	}
	var req conversationFileRequest
	if err := json.Unmarshal([]byte(message), &req); err != nil || req.Type != "zwai:conversation-file" {
		return false
	}
	if req.RequestID == "" {
		return true
	}
	saved, err := saveConversationFile(window, req)
	result, _ := json.Marshal(map[string]any{"requestId": req.RequestID, "saved": saved, "failed": err != nil})
	expected, _ := url.Parse(expectedURL)
	trustedOrigin, _ := json.Marshal(expected.Scheme + "://" + expected.Host)
	window.ExecJS(fmt.Sprintf(`if(window.location.origin===%s){window.dispatchEvent(new CustomEvent("zwai:conversation-file-result",{detail:%s}));}`, trustedOrigin, result))
	return true
}

func saveConversationFile(window application.Window, req conversationFileRequest) (bool, error) {
	ext := filepath.Ext(req.Filename)
	if len(req.Filename) > 255 || strings.ContainsAny(req.Filename, `<>:"/\|?*`) || strings.IndexFunc(req.Filename, unicode.IsControl) >= 0 ||
		!filepath.IsLocal(req.Filename) || strings.TrimSpace(strings.TrimSuffix(req.Filename, ext)) == "" {
		return false, errors.New("invalid suggested filename")
	}
	switch {
	case ext == ".pdf" && bytes.HasPrefix(req.Data, []byte("%PDF-")) && bytes.HasSuffix(bytes.TrimSpace(req.Data), []byte("%%EOF")):
	case ext == ".md" && bytes.HasPrefix(req.Data, []byte("# ")) && utf8.Valid(req.Data):
	default:
		return false, errors.New("invalid conversation file")
	}
	path, err := saveFileDialog(&application.SaveFileDialogOptions{
		Window: window, CanCreateDirectories: true, Title: req.Title, ButtonText: req.ButtonText, Filename: req.Filename,
		Filters: []application.FileFilter{{DisplayName: strings.ToUpper(ext[1:]), Pattern: "*" + ext}},
	})
	if err != nil || path == "" {
		return false, err
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ext) {
		return false, errors.New("unexpected destination")
	}
	if stat, err := os.Lstat(path); !os.IsNotExist(err) && (err != nil || !stat.Mode().IsRegular()) {
		return false, errors.New("expected a regular file")
	}
	// Publish only a complete, private file. Failure preserves an existing
	// document, and a link placed after the check cannot redirect the write.
	file, err := os.CreateTemp(filepath.Dir(path), ".zwai-export-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(req.Data)
	closeErr := file.Close()
	if err = errors.Join(err, closeErr); err == nil {
		err = os.Rename(file.Name(), path)
	}
	return err == nil, err
}
