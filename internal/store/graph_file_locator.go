package store

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/write"
)

type graphFileLocator struct {
	argument    string
	absolute    string
	end         int
	defaultBase bool
}

// A quote containing any part of a verified descendant locator needs an
// independent observation before the ancestor can become a subject.
func (w *graphWriter) citesDescendantFileLocator(directory string) (bool, error) {
	if len(w.evidence) == 0 || hasGraphParentSegment(directory) {
		return false, nil
	}
	for _, evidence := range w.evidence {
		if evidence.Span == nil {
			continue
		}
		locator, err := w.verifiedFileLocator(evidence)
		if err != nil {
			return false, err
		}
		if evidence.Span.Start < locator.end &&
			(graphLocatorAncestor(directory, locator.argument) || graphLocatorAncestor(directory, locator.absolute)) {
			return true, nil
		}
	}
	return false, nil
}

func graphLocatorAncestor(directory, file string) bool {
	return graphAbsolutePath(directory) == graphAbsolutePath(file) && strings.HasPrefix(file, directory+"/")
}

func (w *graphWriter) verifiedFileLocator(evidence graph.Evidence) (graphFileLocator, error) {
	if locator, ok := w.fileLocatorCache[evidence.Seq]; ok {
		return locator, nil
	}
	var locator graphFileLocator
	var result Event
	if err := w.tx.Take(&result, "thread_id = ? AND turn_id = ? AND seq = ?", evidence.ThreadID, evidence.TurnID, evidence.Seq).Error; err != nil {
		return locator, err
	}
	if head, _, _ := strings.Cut(result.Text, "\n"); result.Kind == "tool_result" && result.Err == "" && result.ToolCallID != "" &&
		!result.WorkRecordPayload && (strings.HasPrefix(head, "encoding=") || strings.HasPrefix(head, "Updated file ") ||
		strings.HasPrefix(head, "ok: replaced block in ") || strings.HasPrefix(head, "ok: patched ")) {
		var calls []Event
		if err := w.tx.Select("seq", "text", "work_record_payload").Where(`thread_id = ? AND turn_id = ? AND tool_call_id = ? AND kind = 'tool_call'
			AND COALESCE(agent_id, '') = ? AND COALESCE(worker_generation,0) = ? AND COALESCE(tool_receipt_scope,'') = ?`,
			result.ThreadID, result.TurnID, result.ToolCallID, result.AgentID, result.WorkerGeneration, result.ToolReceiptScope).
			Limit(2).Find(&calls).Error; err != nil {
			return locator, err
		}
		if len(calls) == 1 && calls[0].Seq < result.Seq && !calls[0].WorkRecordPayload {
			locator = parseGraphFileLocator(calls[0].Text, result.Text)
		}
	}
	if w.fileLocatorCache == nil {
		w.fileLocatorCache = map[int64]graphFileLocator{}
	}
	w.fileLocatorCache[evidence.Seq] = locator
	return locator, nil
}

func parseGraphFileLocator(call, result string) graphFileLocator {
	tool, raw, ok := strings.Cut(call, "(")
	if !ok || (tool != read.ToolName && tool != write.ToolName && tool != edit.ToolName) {
		return graphFileLocator{}
	}
	argsJSON, ok := strings.CutSuffix(raw, ")")
	var args struct {
		File string `json:"file_path"`
		Base string `json:"base_dir"`
	}
	if !ok || json.Unmarshal([]byte(argsJSON), &args) != nil {
		return graphFileLocator{}
	}
	file := graphLocatorPath(args.File)
	if file == "" {
		return graphFileLocator{}
	}
	line, _, _ := strings.Cut(result, "\n")
	locator := graphFileLocator{argument: file, end: len(line), defaultBase: strings.TrimSpace(args.Base) == ""}
	switch tool {
	case read.ToolName:
		if !graphReadLocatorLine(line, args.File) {
			return graphFileLocator{}
		}
	case edit.ToolName:
		text := strings.TrimSuffix(result, "\n")
		if text != "ok: replaced block in "+args.File && text != "ok: patched "+args.File {
			return graphFileLocator{}
		}
	case write.ToolName:
		written := graphWrittenPath(result)
		if written == "" || (graphAbsolutePath(file) && written != file) ||
			(!graphAbsolutePath(file) && !strings.HasSuffix(written, "/"+file)) {
			return graphFileLocator{}
		}
		locator.absolute = written
	}
	if graphAbsolutePath(file) {
		locator.absolute = file
	} else if base := graphLocatorPath(args.Base); locator.absolute == "" && graphAbsolutePath(base) {
		locator.absolute = path.Join(base, file)
	}
	return locator
}

func graphLocatorPath(raw string) string {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\r\n\x00") ||
		strings.HasPrefix(strings.ReplaceAll(raw, "\\", "/"), "//") {
		return ""
	}
	name, err := graph.NormalizePath(raw)
	if err != nil || hasGraphParentSegment(name) {
		return ""
	}
	return name
}

func graphReadLocatorLine(line, argument string) bool {
	encoding, numbers, ok := strings.Cut(line, " path="+argument+" offset=")
	if !ok || !strings.HasPrefix(encoding, "encoding=") || encoding == "encoding=" || strings.ContainsAny(encoding, " \t") {
		return false
	}
	offset, limit, ok := strings.Cut(numbers, " limit=")
	first, err1 := strconv.ParseUint(offset, 10, 64)
	count, err2 := strconv.ParseUint(limit, 10, 64)
	return ok && err1 == nil && err2 == nil && first > 0 && count > 0
}
