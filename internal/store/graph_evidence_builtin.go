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
			if !substantiveGraphText(receipt.Result) || graphResultCannotSettle(receipt.Result) {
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
		if receipt.Type == "mcp_call" {
			var details struct {
				Name   string `json:"name"`
				Output string `json:"output"`
				Error  any    `json:"error"`
			}
			if len(receipt.Details) > 0 {
				_ = json.Unmarshal(receipt.Details, &details)
			}
			if details.Name != "" {
				info.Tool = details.Name
			}
			switch receipt.Status {
			case "in_progress", "calling", "incomplete":
				info.Call = true
				return info, true
			case "completed":
				body := strings.TrimSpace(details.Output)
				if body == "" || details.Error != nil || !substantiveGraphText(body) || graphResultCannotSettle(body) {
					return graphBuiltinCitation{}, false
				}
				info.Body = body
				info.Result = true
				info.Call = true
				return info, true
			default:
				return graphBuiltinCitation{}, false
			}
		}
		switch receipt.Status {
		case "in_progress", "incomplete":
			info.Call = true
			return info, true
		case "completed":
			body := strings.TrimSpace(string(receipt.Details))
			if body == "" || body == "null" || !substantiveGraphText(body) || graphResultCannotSettle(body) {
				return graphBuiltinCitation{}, false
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
