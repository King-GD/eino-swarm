// Package conversationdoc holds the public, text-only projection shared by
// local downloads and explicit Gateway snapshots.
package conversationdoc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// Message contains only the visible role and body of a saved chat entry.
type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Document is the entire allowlist for data leaving the local conversation.
type Document struct {
	Title    string    `json:"title"`
	Messages []Message `json:"messages"`
}

// Selection references the specific preview a person reviewed.
type Selection struct {
	Revision  string `json:"revision"`
	Indices   []int  `json:"indices"`
	HideTitle bool   `json:"hide_title"`
}

// ErrChanged means the saved content no longer matches the reviewed preview.
var ErrChanged = errors.New("the conversation changed, review it again")

// ErrSelection rejects a missing, duplicate, reordered or unknown message.
var ErrSelection = errors.New("invalid conversation selection")

// Revision binds positions and content to one task, including after rewinds.
func (d Document) Revision(threadID string) string {
	raw, _ := json.Marshal(d) // The closed wire shape contains only strings and lists.
	h := sha256.New()
	h.Write([]byte(threadID))
	h.Write([]byte{0})
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// Select reproduces just the checked entries without accepting any replacement
// text from the renderer. An empty selection never defaults to the whole task.
func (d Document) Select(threadID string, s Selection) (Document, error) {
	if s.Revision == "" || len(s.Indices) == 0 {
		return Document{}, ErrSelection
	}
	if s.Revision != d.Revision(threadID) {
		return Document{}, ErrChanged
	}
	var out Document
	if !s.HideTitle {
		out.Title = d.Title
	}
	prev := -1
	for _, index := range s.Indices {
		if index <= prev || index >= len(d.Messages) {
			return Document{}, ErrSelection
		}
		out.Messages = append(out.Messages, d.Messages[index])
		prev = index
	}
	return out, nil
}

func (d Document) title(zh bool) string {
	if strings.TrimSpace(d.Title) != "" {
		return strings.Join(strings.Fields(d.Title), " ")
	}
	if zh {
		return "未命名对话"
	}
	return "Untitled conversation"
}

func (m Message) label(zh bool) string {
	if m.Role == "user" {
		if zh {
			return "用户"
		}
		return "User"
	}
	if zh {
		return "助手"
	}
	return "Assistant"
}

// Markdown preserves code fences and other author-supplied Markdown as source.
func (d Document) Markdown(zh bool) []byte {
	var b strings.Builder
	b.WriteString("# " + d.title(zh) + "\n")
	for _, m := range d.Messages {
		b.WriteString("\n## " + m.label(zh) + "\n\n")
		b.WriteString(m.Text)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}
