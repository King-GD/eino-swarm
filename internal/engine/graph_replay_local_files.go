package engine

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/write"
)

func replayReceiptFile(receipt store.GraphReplayReceipt) string {
	name := toolCallName(receipt.CallText)
	result := strings.TrimSuffix(receipt.Text, "\n")
	switch name {
	case write.ToolName:
		// Write reports the resolved absolute path, including for old relative calls.
		file, ok := strings.CutPrefix(result, "Updated file ")
		end := strings.LastIndex(file, " (")
		if !ok || end <= 0 || !strings.HasSuffix(file, " bytes)") {
			return ""
		}
		if _, err := strconv.ParseUint(file[end+2:len(file)-len(" bytes)")], 10, 64); err != nil {
			return ""
		}
		return replayAbsolutePath(file[:end])
	case read.ToolName, edit.ToolName:
		// These receipts echo the path as supplied. A relative path without a
		// recorded absolute base cannot be resolved from today's workspace.
		var args struct {
			File string `json:"file_path"`
			Base string `json:"base_dir"`
		}
		_, raw, ok := strings.Cut(receipt.CallText, "(")
		if !ok || !strings.HasSuffix(raw, ")") || json.Unmarshal([]byte(strings.TrimSuffix(raw, ")")), &args) != nil || args.File == "" {
			return ""
		}
		if name == read.ToolName {
			header, _, _ := strings.Cut(result, "\n")
			if !strings.HasPrefix(header, "encoding=") || !strings.Contains(header, " path="+args.File+" offset=") || !strings.Contains(header, " limit=") {
				return ""
			}
		} else if result != "ok: replaced block in "+args.File && result != "ok: patched "+args.File {
			return ""
		}
		if absolute := replayAbsolutePath(args.File); absolute != "" {
			return absolute
		}
		base := replayAbsolutePath(args.Base)
		if base == "" || strings.TrimSpace(args.File) != args.File || strings.ContainsAny(args.File, ":\\\r\n") || strings.HasPrefix(args.File, "/") {
			return ""
		}
		return replayAbsolutePath(path.Join(base, args.File))
	}
	return ""
}

func replayAbsolutePath(value string) string {
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	windows := len(value) >= 3 && ((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) &&
		value[1] == ':' && (value[2] == '/' || value[2] == '\\')
	if windows {
		value = strings.ReplaceAll(value, "\\", "/")
		value = value[:2] + path.Clean(value[2:])
	} else if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.Contains(value, "\\") {
		return ""
	} else {
		value = path.Clean(value)
	}
	if strings.TrimSpace(value) != value {
		return ""
	}
	normalized, _ := graph.NormalizePath(value)
	return normalized
}

func fileGraphBatch(file string) graph.Batch {
	parent := replayAbsolutePath(path.Dir(file))
	if parent == "" || parent == file || len([]rune(file)) > graph.MaxEvidenceURL {
		return graph.Batch{}
	}
	return graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "file", Kind: "file", Attrs: map[string]any{"path": file}},
			{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": parent}},
		},
		Links: []graph.LinkInput{{From: "file", To: "directory", Rel: "in_directory"}},
	}
}

// fileAncestorBatch continues in_directory above the immediate parent. The
// direct pair stays in the original receipt. The chain stops before the
// filesystem root, so two volumes are not glued together by "/" or "C:".
func fileAncestorBatch(file string) graph.Batch {
	parent := replayAbsolutePath(path.Dir(file))
	if parent == "" || parent == file || len([]rune(file)) > graph.MaxEvidenceURL {
		return graph.Batch{}
	}
	batch := graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "file", Kind: "file", Attrs: map[string]any{"path": file}},
		{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": parent}},
	}}
	current, prev := parent, "directory"
	for len(batch.Subjects) < 48 {
		next := replayAbsolutePath(path.Dir(current))
		if next == "" || next == current || len([]rune(next)) > graph.MaxEvidenceURL {
			break
		}
		ref := "dir-" + strconv.Itoa(len(batch.Subjects))
		batch.Subjects = append(batch.Subjects, graph.SubjectInput{Ref: ref, Kind: "file", Attrs: map[string]any{"path": next}})
		batch.Links = append(batch.Links, graph.LinkInput{From: prev, To: ref, Rel: "in_directory"})
		prev, current = ref, next
	}
	return batch
}
