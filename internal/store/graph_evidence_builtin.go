package store

import (
	"encoding/json"
	"strings"
)

// graphBuiltinCitation describes a completed cloud receipt that can settle a
// work-graph claim without fabricating a local tool_call/tool_result pair.
type graphBuiltinCitation struct {
	Tool   string
	Body   string
	Key    string
	Call   bool // true when this row is only the earlier lifecycle/start marker
	Result bool // true when this row carries the citable completed body
}

func graphBuiltinCitationInfo(event Event) (graphBuiltinCitation, bool) {
	if event.Kind != "builtin_tool" || event.WorkRecordPayload || event.Err != "" || event.Seq <= 0 || event.TurnID == "" {
		return graphBuiltinCitation{}, false
	}
	if len(event.Text) == 0 || len(event.Text) > 64<<10 {
		return graphBuiltinCitation{}, false
	}
	var receipt struct {
		Type     string          `json:"type"`
		Request  string          `json:"request_id"`
		ID       string          `json:"id"`
		Agent    bool            `json:"agent"`
		ToolName string          `json:"tool_name"`
		Status   string          `json:"status"`
		Result   string          `json:"result"`
		Details  json.RawMessage `json:"details"`
	}
	if json.Unmarshal([]byte(event.Text), &receipt) != nil || receipt.ID == "" || receipt.Status == "" {
		return graphBuiltinCitation{}, false
	}
	switch receipt.Type {
	case "aigateway.tool":
		if receipt.Request == "" || receipt.ToolName == "" || receipt.Agent {
			return graphBuiltinCitation{}, false
		}
		info := graphBuiltinCitation{
			Tool: receipt.ToolName,
			Key:  "aigateway\x00" + receipt.Request + "\x00" + receipt.ID,
		}
		switch receipt.Status {
		case "started", "running":
			info.Call = true
			return info, true
		case "completed":
			if !substantiveGraphText(receipt.Result) || ToolResultCannotSettle(receipt.Result) {
				return graphBuiltinCitation{}, false
			}
			info.Body = receipt.Result
			info.Result = true
			info.Call = true
			return info, true
		default:
			return graphBuiltinCitation{}, false
		}
	case "mcp_call", "web_search_call", "file_search_call", "code_interpreter_call":
		info := graphBuiltinCitation{
			Tool: receipt.Type,
			Key:  receipt.Type + "\x00" + receipt.ID,
		}
		switch receipt.Status {
		case "in_progress", "incomplete":
			info.Call = true
			if name := hostedCallToolName(receipt.Details); name != "" && receipt.Type == "mcp_call" {
				info.Tool = name
			}
			return info, true
		case "calling":
			if receipt.Type != "mcp_call" {
				return graphBuiltinCitation{}, false
			}
			info.Call = true
			if name := hostedCallToolName(receipt.Details); name != "" {
				info.Tool = name
			}
			return info, true
		case "completed":
			body, tool, ok := hostedCallCitationBody(receipt.Type, receipt.Details)
			if !ok {
				return graphBuiltinCitation{}, false
			}
			if tool != "" {
				info.Tool = tool
			}
			info.Body = body
			info.Result = true
			info.Call = true
			return info, true
		default:
			return graphBuiltinCitation{}, false
		}
	default:
		return graphBuiltinCitation{}, false
	}
}

func graphBuiltinCitationBody(event Event) (tool, body string, ok bool) {
	info, ok := graphBuiltinCitationInfo(event)
	if !ok || !info.Result || info.Body == "" {
		return "", "", false
	}
	return info.Tool, info.Body, true
}

// SessionMemoryBuiltin is one citable hosted body or one Gateway agent_output
// fragment. Fragments that share Key must be concatenated in Index order
// before briefing clip limits apply — Gateway sends increments, not snapshots.
type SessionMemoryBuiltin struct {
	Tool  string
	Body  string
	Key   string // non-empty for agent_output.v2 fragments that need assembly
	Index int
}

// SessionMemoryBuiltinProjection projects a cloud builtin_tool receipt into
// session briefing evidence. Completed hosted results reuse the graph citation
// body rule. Gateway agent answers yield agent_output.v2 fragments (raw text,
// including leading spaces) so callers can assemble one answer per call.
// Status-only completions and agent reasoning stay out.
func SessionMemoryBuiltinProjection(event Event) (SessionMemoryBuiltin, bool) {
	if event.Kind != "builtin_tool" || event.WorkRecordPayload || event.Err != "" {
		return SessionMemoryBuiltin{}, false
	}
	if tool, body, ok := graphBuiltinCitationBody(event); ok {
		return SessionMemoryBuiltin{Tool: tool, Body: body}, true
	}
	if len(event.Text) == 0 || len(event.Text) > 64<<10 {
		return SessionMemoryBuiltin{}, false
	}
	var receipt struct {
		Type       string `json:"type"`
		Request    string `json:"request_id"`
		ID         string `json:"id"`
		Agent      bool   `json:"agent"`
		ToolName   string `json:"tool_name"`
		Status     string `json:"status"`
		Schema     string `json:"schema"`
		EventIndex *int   `json:"event_index"`
		Text       string `json:"text"`
	}
	if json.Unmarshal([]byte(event.Text), &receipt) != nil || receipt.Type != "aigateway.tool" ||
		receipt.Request == "" || receipt.ID == "" || !receipt.Agent || receipt.Schema != "agent_output.v2" ||
		receipt.EventIndex == nil || *receipt.EventIndex < 0 || *receipt.EventIndex > 256 {
		return SessionMemoryBuiltin{}, false
	}
	// Keep Gateway's exact fragment text, including leading spaces used to join
	// increments. Emptiness and settlement checks run on the assembled body.
	if receipt.Text == "" {
		return SessionMemoryBuiltin{}, false
	}
	tool := strings.TrimSpace(receipt.ToolName)
	if tool == "" {
		tool = "agent"
	}
	return SessionMemoryBuiltin{
		Tool:  tool,
		Body:  receipt.Text,
		Key:   "aigateway\x00" + receipt.Request + "\x00" + receipt.ID + "\x00output",
		Index: *receipt.EventIndex,
	}, true
}

// SessionMemoryBuiltinBody is the single-event projection used by review lines.
// Agent output fragments are returned individually; session memory assembles them.
func SessionMemoryBuiltinBody(event Event) (tool, body, dedupeKey string, ok bool) {
	part, ok := SessionMemoryBuiltinProjection(event)
	if !ok {
		return "", "", "", false
	}
	return part.Tool, part.Body, part.Key, true
}

func hostedCallToolName(details json.RawMessage) string {
	var item struct {
		Name string `json:"name"`
	}
	if len(details) == 0 || json.Unmarshal(details, &item) != nil {
		return ""
	}
	return strings.TrimSpace(item.Name)
}

// hostedCallCitationBody extracts returned evidence from a Responses hosted
// tool item. Lifecycle metadata and input-only fields are not citable bodies.
func hostedCallCitationBody(callType string, details json.RawMessage) (body, tool string, ok bool) {
	if len(details) == 0 || string(details) == "null" {
		return "", "", false
	}
	var item map[string]json.RawMessage
	if json.Unmarshal(details, &item) != nil {
		return "", "", false
	}
	tool = hostedCallToolName(details)
	switch callType {
	case "mcp_call":
		if raw, present := item["error"]; present && string(raw) != "null" {
			return "", "", false
		}
		body, ok = hostedStringEvidence(item, "output")
		return body, tool, ok
	case "web_search_call":
		body, ok = hostedJSONEvidence(item, "results", "output", "content")
		return body, tool, ok
	case "file_search_call":
		body, ok = hostedJSONEvidence(item, "results", "output")
		return body, tool, ok
	case "code_interpreter_call":
		body, ok = hostedJSONEvidence(item, "outputs", "output")
		return body, tool, ok
	default:
		return "", "", false
	}
}

func hostedStringEvidence(item map[string]json.RawMessage, name string) (string, bool) {
	raw, ok := item[name]
	if !ok {
		return "", false
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" || !substantiveGraphText(text) || ToolResultCannotSettle(text) {
		return "", false
	}
	return text, true
}

func hostedJSONEvidence(item map[string]json.RawMessage, names ...string) (string, bool) {
	for _, name := range names {
		raw, ok := item[name]
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" || trimmed == "null" || trimmed == "[]" || trimmed == "{}" {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			text = strings.TrimSpace(text)
			if text != "" && substantiveGraphText(text) && !ToolResultCannotSettle(text) {
				return text, true
			}
			continue
		}
		if !json.Valid(raw) {
			continue
		}
		if substantiveGraphText(trimmed) && !ToolResultCannotSettle(trimmed) {
			return trimmed, true
		}
	}
	return "", false
}
