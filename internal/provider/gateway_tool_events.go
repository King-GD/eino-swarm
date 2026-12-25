package provider

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

const (
	gatewayToolEventType  = "aigateway.tool"
	gatewayAgentReasoning = "agent_reasoning.v2"
	gatewayAgentOutput    = "agent_output.v2"
	gatewayToolResult     = "tool_result.v2"
	gatewayToolFrameMax   = 16 << 10
	gatewayToolResultMax  = 32 << 10
	// Result frames need room for the JSON envelope around a max payload.
	gatewayToolResultFrameMax = gatewayToolResultMax + 4<<10
)

type gatewayToolObserverKey struct{}

var gatewayToolErrorCode = regexp.MustCompile(`^[a-z0-9_]{1,128}$`)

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
	// Result is the Gateway-approved tool output retained on completion so
	// work-graph citations can quote the original text. Chat projections omit it.
	Result       string `json:"result,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
	// ReasoningSoFar is the provider's cumulative thinking at this receipt.
	// Hosted-tool recording can precede the swarm notification of that thinking,
	// so the engine uses this snapshot to flush the paragraph before the tool row.
	ReasoningSoFar string `json:"-"`
}

type gatewayToolCall struct {
	GatewayToolLifecycle
	lastContentIndex int
}

type gatewayToolStream struct {
	requestID string
	observe   func(GatewayToolLifecycle)
	active    map[string]gatewayToolCall
	reasoning string
}

func (s *gatewayToolStream) noteReasoning(text string) {
	if s == nil {
		return
	}
	s.reasoning = text
}

// HostedToolStreamError preserves a failed stream's cause after the Gateway
// confirmed dispatch. Reposting can repeat the hosted work.
type HostedToolStreamError struct {
	cause       error
	Interrupted bool
}

func (e *HostedToolStreamError) Error() string {
	if !e.Interrupted {
		return e.cause.Error()
	}
	return "the gateway response was interrupted after a hosted tool started"
}

func (e *HostedToolStreamError) Unwrap() error { return e.cause }

func (s *gatewayToolStream) markFailure(err error, terminal bool) error {
	// Settled calls leave tombstones in the map. They also confirm execution.
	if s == nil || len(s.active) == 0 {
		return err
	}
	return &HostedToolStreamError{cause: err, Interrupted: !terminal}
}

func newGatewayToolStream(ctx context.Context, requestID string) *gatewayToolStream {
	observe, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle))
	if observe == nil || requestID == "" {
		return nil
	}
	stream := &gatewayToolStream{requestID: requestID, active: map[string]gatewayToolCall{}}
	stream.observe = func(event GatewayToolLifecycle) {
		event.ReasoningSoFar = stream.reasoning
		observe(event)
	}
	return stream
}

func (s *gatewayToolStream) accept(raw string) {
	if s == nil || len(raw) == 0 || len(raw) > gatewayToolResultFrameMax {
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
		Message        json.RawMessage `json:"message"`
		ErrorCode      json.RawMessage `json:"error_code"`
		Schema         string          `json:"schema"`
		Data           json.RawMessage `json:"data"`
		DefaultDisplay bool            `json:"default_display"`
	}
	if json.Unmarshal([]byte(raw), &event) != nil || event.Type != gatewayToolEventType ||
		event.Version != "2" || event.RequestID != s.requestID {
		return
	}
	oversized := len(raw) > gatewayToolFrameMax
	call, known := s.active[event.CallID]
	matches := call.ToolName != "" && call.ToolName == event.ToolName && call.ParentCallID == event.ParentCallID
	if event.Kind == "data" && event.Status == "running" && matches {
		switch event.Schema {
		case "tool_arguments.v2":
			if oversized || !event.DefaultDisplay || len(event.Data) == 0 || len(event.Data) > 8<<10 || event.Data[0] != '{' {
				return
			}
			call.Arguments = string(event.Data)
			var message string
			if json.Unmarshal(event.Message, &message) == nil && len(message) <= 512 {
				call.Message = message
			}
		case "agent_progress.v2":
			if oversized {
				return
			}
			var progress struct{ Stage string }
			if json.Unmarshal(event.Data, &progress) != nil || (progress.Stage != "analyzing" && progress.Stage != "using_tools" && progress.Stage != "reviewing_results") {
				return
			}
			call.Stage = progress.Stage
		case gatewayAgentReasoning, gatewayAgentOutput:
			if oversized {
				return
			}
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
		case gatewayToolResult:
			// Keep the body for the completed receipt only. Observing it here
			// would publish private tool output into the chat projection path.
			if call.Agent {
				return
			}
			result, ok := gatewayToolResultData(event.Data)
			if !ok {
				return
			}
			call.Result = result
			s.active[event.CallID] = call
			return
		default:
			return
		}
		if oversized {
			return
		}
		call.Status = "running"
		s.active[event.CallID] = call
		s.observe(call.GatewayToolLifecycle)
		return
	}
	if oversized || event.Kind != "lifecycle" {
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
		var code string
		if event.Status == "failed" && json.Unmarshal(event.ErrorCode, &code) == nil && gatewayToolErrorCode.MatchString(code) {
			call.ErrorCode = code
			var message string
			if json.Unmarshal(event.Message, &message) == nil && len(message) <= 512 && strings.IndexFunc(message, func(r rune) bool {
				return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
			}) < 0 {
				call.ErrorMessage = message
			}
		}
		s.active[event.CallID] = gatewayToolCall{}
	default:
		return
	}
	s.observe(call.GatewayToolLifecycle)
}

func gatewayToolIdentity(value string) bool {
	return len(value) <= 256 && strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) < 0
}

func gatewayToolResultData(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || len(raw) > gatewayToolResultMax {
		return "", false
	}
	var content struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &content) == nil && content.Text != "" && len(content.Text) <= gatewayToolResultMax &&
		strings.IndexFunc(content.Text, unicode.IsControl) < 0 {
		return content.Text, true
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && text != "" && len(text) <= gatewayToolResultMax &&
		strings.IndexFunc(text, unicode.IsControl) < 0 {
		return text, true
	}
	if (raw[0] == '{' || raw[0] == '[') && json.Valid(raw) && strings.IndexFunc(string(raw), unicode.IsControl) < 0 {
		return string(raw), true
	}
	return "", false
}
