package provider

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
)

const (
	gatewayToolEventType  = "aigateway.tool"
	gatewayAgentReasoning = "agent_reasoning.v2"
	gatewayAgentOutput    = "agent_output.v2"
)

type gatewayToolObserverKey struct{}

// GatewayToolLifecycle describes an already server-owned tool invocation.
// It carries public identity, status and optional Gateway-approved details.
type GatewayToolLifecycle struct {
	RequestID    string `json:"request_id"`
	CallID       string `json:"id"`
	ParentCallID string `json:"parent_call_id,omitempty"`
	Agent        bool   `json:"agent,omitempty"`
	Schema       string `json:"schema,omitempty"`
	EventIndex   *int   `json:"event_index,omitempty"`
	Text         string `json:"text,omitempty"`
	ToolName     string `json:"tool_name"`
	Status       string `json:"status"`
	Description  string `json:"description,omitempty"`
	Message      string `json:"message,omitempty"`
	Stage        string `json:"stage,omitempty"`
	Arguments    string `json:"arguments,omitempty"`
}

type gatewayToolCall struct {
	GatewayToolLifecycle
	lastContentIndex int
}

type gatewayToolStream struct {
	requestID string
	observe   func(GatewayToolLifecycle)
	active    map[string]gatewayToolCall
}

func newGatewayToolStream(ctx context.Context, requestID string) *gatewayToolStream {
	observe, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle))
	if observe == nil || requestID == "" {
		return nil
	}
	return &gatewayToolStream{requestID: requestID, observe: observe, active: map[string]gatewayToolCall{}}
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
		ParentCallID   string          `json:"parent_call_id"`
		Agent          bool            `json:"agent"`
		EventIndex     *int            `json:"event_index"`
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
	matches := call.ToolName != "" && call.ToolName == event.ToolName && call.ParentCallID == event.ParentCallID
	if event.Kind == "data" && event.Status == "running" && matches {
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
		case gatewayAgentReasoning, gatewayAgentOutput:
			var content struct {
				Text string `json:"text"`
			}
			if event.EventIndex == nil || *event.EventIndex <= call.lastContentIndex || *event.EventIndex > 256 ||
				json.Unmarshal(event.Data, &content) != nil || content.Text == "" ||
				(event.Schema == gatewayAgentOutput && !call.Agent) {
				return
			}
			// The earlier v2 Gateway marked reasoning by schema alone.
			call.Agent = true
			call.lastContentIndex = *event.EventIndex
			s.active[event.CallID] = call
			s.observe(GatewayToolLifecycle{
				RequestID: call.RequestID, CallID: call.CallID, ParentCallID: call.ParentCallID,
				Agent: true, ToolName: call.ToolName, Status: "running",
				Schema: event.Schema, EventIndex: event.EventIndex, Text: content.Text,
			})
			return
		default:
			return
		}
		call.Status = "running"
		s.active[event.CallID] = call
		s.observe(call.GatewayToolLifecycle)
		return
	}
	if event.Kind != "lifecycle" {
		return
	}
	switch event.Status {
	case "started":
		if known || len(s.active) >= 4096 || !gatewayToolIdentity(event.CallID) ||
			!gatewayToolIdentity(event.ToolName) ||
			(event.ParentCallID != "" && s.active[event.ParentCallID].ToolName == "") {
			return
		}
		call = gatewayToolCall{
			GatewayToolLifecycle: GatewayToolLifecycle{
				RequestID: s.requestID, CallID: event.CallID, ParentCallID: event.ParentCallID,
				Agent: event.Agent, ToolName: event.ToolName, Status: event.Status,
			},
			lastContentIndex: -1,
		}
		if len(event.Description) <= 512 {
			call.Description = event.Description
		}
		s.active[event.CallID] = call
	case "completed", "failed", "cancelled":
		if !matches {
			return
		}
		call.Status = event.Status
		call.Stage = ""
		s.active[event.CallID] = gatewayToolCall{}
	default:
		return
	}
	s.observe(call.GatewayToolLifecycle)
}

func gatewayToolIdentity(value string) bool {
	return len(value) <= 256 && strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) < 0
}
