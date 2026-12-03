package store

import (
	"encoding/json"
	"maps"
	"path"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-tools/write"
)

// strictFileAttrs resolves a relative file only when the same paired tool
// call and successful result witness its complete absolute identity.
func (w *graphWriter) strictFileAttrs(attrs map[string]any) (map[string]any, error) {
	name, _ := attrs["path"].(string)
	relative, err := graph.NormalizePath(name)
	if err != nil || graphAbsolutePath(relative) || hasGraphParentSegment(relative) {
		return attrs, nil // Keep unknown or ambiguous paths for ordinary identity validation.
	}
	var canonical string
	for _, evidence := range w.evidence {
		absolute, err := w.graphWrittenFile(evidence, relative)
		if err != nil {
			return nil, err
		}
		if absolute == "" {
			continue
		}
		if canonical != "" && canonical != absolute {
			return attrs, nil
		}
		canonical = absolute
	}
	if canonical == "" {
		return attrs, nil
	}
	resolved := maps.Clone(attrs)
	resolved["path"] = canonical
	return resolved, nil
}

func (w *graphWriter) graphWrittenFile(evidence graph.Evidence, relative string) (string, error) {
	var result Event
	if err := w.tx.Take(&result, "thread_id = ? AND turn_id = ? AND seq = ?", evidence.ThreadID, evidence.TurnID, evidence.Seq).Error; err != nil {
		return "", err
	}
	if evidence.Span == nil || result.Kind != "tool_result" || result.Err != "" || result.ToolCallID == "" {
		return "", nil
	}
	absolute := graphWrittenPath(result.Text)
	span := evidence.Span
	if absolute == "" || !strings.HasSuffix(absolute, "/"+relative) || span.Start < 0 || span.End < span.Start || span.End > len(result.Text) ||
		!strings.Contains(strings.ReplaceAll(result.Text[span.Start:span.End], `\`, "/"), absolute) {
		return "", nil
	}
	var calls []Event
	if err := w.tx.Select("seq", "text").Where(`thread_id = ? AND turn_id = ? AND tool_call_id = ? AND kind = 'tool_call'
		AND COALESCE(agent_id, '') = ? AND COALESCE(worker_generation, 0) = ? AND COALESCE(tool_receipt_scope, '') = ?`,
		result.ThreadID, result.TurnID, result.ToolCallID, result.AgentID, result.WorkerGeneration, result.ToolReceiptScope).
		Limit(2).Find(&calls).Error; err != nil {
		return "", err
	}
	if len(calls) != 1 || calls[0].Seq >= result.Seq {
		return "", nil
	}
	argText, ok := strings.CutPrefix(calls[0].Text, write.ToolName+"(")
	var args struct {
		FilePath string `json:"file_path"`
	}
	if !ok || !strings.HasSuffix(argText, ")") || json.Unmarshal([]byte(strings.TrimSuffix(argText, ")")), &args) != nil {
		return "", nil
	}
	requested, err := graph.NormalizePath(args.FilePath)
	if err != nil || requested != relative || strings.TrimSpace(args.FilePath) != args.FilePath {
		return "", nil
	}
	return absolute, nil
}

func graphWrittenPath(text string) string {
	value, ok := strings.CutPrefix(strings.TrimSuffix(text, "\n"), "Updated file ")
	text, okSuffix := strings.CutSuffix(value, " bytes)")
	last := strings.LastIndex(text, " (")
	if !ok || !okSuffix || last <= 0 {
		return ""
	}
	if _, err := strconv.ParseUint(text[last+2:], 10, 64); err != nil {
		return ""
	}
	value = text[:last]
	name, err := graph.NormalizePath(value)
	if err != nil || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n\x00") || !graphAbsolutePath(name) || hasGraphParentSegment(name) {
		return ""
	}
	return name
}

func graphAbsolutePath(name string) bool {
	return path.IsAbs(name) || (len(name) >= 3 && name[1:3] == ":/" &&
		(name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z'))
}

func hasGraphParentSegment(name string) bool {
	return strings.Contains("/"+name+"/", "/../")
}
