package provider

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
)

const gatewayToolEventType = "aigateway.tool"

type gatewayToolObserverKey struct{}

// GatewayToolLifecycle describes an already server-owned tool invocation.
// It carries public identity, status and optional Gateway-approved details.
type GatewayToolLifecycle struct {
	RequestID   string `json:"request_id"`
	CallID      string `json:"id"`
	ToolName    string `json:"tool_name"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
	Message     string `json:"message,omitempty"`
	Stage       string `json:"stage,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
}

type gatewayToolStream struct {
	requestID string
	observe   func(GatewayToolLifecycle)
	active    map[string]GatewayToolLifecycle
}

func newGatewayToolStream(ctx context.Context, requestID string) *gatewayToolStream {
	observe, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle))
	if observe == nil || requestID == "" {
		return nil
	}
	return &gatewayToolStream{requestID: requestID, observe: observe, active: map[string]GatewayToolLifecycle{}}
}

func (s *gatewayToolStream) accept(raw string) {
	if s == nil || len(raw) > 16<<10 {
		return
	}
	var event struct {
		Type           string          `json:"type"`
		Version        string          `json:"version"`
		Kind           string          `json:"kind"`
		RequestID      string          `json:"request_id"`
		CallID         string          `json:"call_id"`
		ToolName       string          `json:"tool_name"`
		Status         string          `json:"status"`
		Description    string          `json:"description"`
		Message        string          `json:"message"`
		Schema         string          `json:"schema"`
		Data           json.RawMessage `json:"data"`
		DefaultDisplay bool            `json:"default_display"`
	}
	if json.Unmarshal([]byte(raw), &event) != nil || event.Type != gatewayToolEventType ||
		event.Version != "2" || event.RequestID != s.requestID {
		return
	}
	call, known := s.active[event.CallID]
	if event.Kind == "data" && event.Status == "running" && call.ToolName != "" && call.ToolName == event.ToolName {
		switch event.Schema {
		case "tool_arguments.v2":
			if !event.DefaultDisplay || len(event.Data) == 0 || len(event.Data) > 8<<10 || event.Data[0] != '{' {
				return
			}
			call.Arguments = string(event.Data)
			if len(event.Message) <= 512 {
				call.Message = event.Message
			}
		case "agent_progress.v2":
			var progress struct{ Stage string }
			if json.Unmarshal(event.Data, &progress) != nil || (progress.Stage != "analyzing" && progress.Stage != "using_tools" && progress.Stage != "reviewing_results") {
				return
			}
			call.Stage = progress.Stage
		default:
			return
		}
		call.Status = "running"
		s.active[event.CallID] = call
		s.observe(call)
		return
	}
	if event.Kind != "lifecycle" {
		return
	}
	switch event.Status {
	case "started":
		if known || len(s.active) >= 4096 || event.CallID == "" || len(event.CallID) > 256 ||
			strings.IndexFunc(event.CallID, unicode.IsControl) >= 0 || strings.TrimSpace(event.ToolName) == "" ||
			len(event.ToolName) > 256 || strings.IndexFunc(event.ToolName, unicode.IsControl) >= 0 {
			return
		}
		call = GatewayToolLifecycle{RequestID: s.requestID, CallID: event.CallID, ToolName: event.ToolName, Status: event.Status}
		if len(event.Description) <= 512 {
			call.Description = event.Description
		}
		s.active[event.CallID] = call
	case "completed", "failed", "cancelled":
		if call.ToolName == "" || call.ToolName != event.ToolName {
			return
		}
		call.Status = event.Status
		call.Stage = ""
		s.active[event.CallID] = GatewayToolLifecycle{}
	default:
		return
	}
	s.observe(call)
}
