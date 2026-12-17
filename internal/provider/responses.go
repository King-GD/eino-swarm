package provider

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	openai "github.com/meguminnnnnnnnn/go-openai"
)

// BuiltinToolEvent is a provider-owned execution receipt. It is never a local
// function call: only the upstream knows when its hosted tool ran.
type BuiltinToolEvent struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Status  string          `json:"status"`
	Action  map[string]any  `json:"action,omitempty"`
	Details json.RawMessage `json:"details,omitempty"`
}

type builtinToolObserverKey struct{}

// WithBuiltinToolObserver observes the hosted tool lifecycle of one model call.
// The callback runs synchronously with Generate or the stream reader goroutine.
func WithBuiltinToolObserver(ctx context.Context, fn func(BuiltinToolEvent)) context.Context {
	return context.WithValue(ctx, builtinToolObserverKey{}, fn)
}

type responsesOptions struct{ reasoning string }

func responsesReasoningOption(effort string) model.Option {
	return model.WrapImplSpecificOptFn(func(o *responsesOptions) { o.reasoning = effort })
}

// responsesModel keeps the Eino boundary while preserving the Responses output
// items needed for a stateless follow-up (including encrypted reasoning).
type responsesModel struct {
	provider     config.Provider
	client       *http.Client
	mu           sync.RWMutex
	tools        []*schema.ToolInfo
	continuation *ResponsesContinuation
	requestGzip  func() bool // current capability of the bound Gateway source
}

func newResponsesModel(p config.Provider) (*responsesModel, error) {
	return newResponsesModelWithClient(p, chatHTTPClient(p.Timeout(), p.FirstByteTimeout()))
}

func newResponsesModelWithClient(p config.Provider, client *http.Client) (*responsesModel, error) {
	tools, err := config.CloneBuiltinTools(p.BuiltinTools)
	if err != nil {
		return nil, err
	}
	p.BuiltinTools = tools
	return &responsesModel{provider: p, client: client}, nil
}

func (m *responsesModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if _, err := responsesTools(nil, tools); err != nil {
		return nil, err
	}
	return &responsesModel{provider: m.provider, client: m.client, tools: append([]*schema.ToolInfo{}, tools...), continuation: m.continuation, requestGzip: m.requestGzip}, nil
}

func (m *responsesModel) BindTools(tools []*schema.ToolInfo) error {
	if _, err := responsesTools(nil, tools); err != nil {
		return err
	}
	m.mu.Lock()
	m.tools = append([]*schema.ToolInfo{}, tools...)
	m.mu.Unlock()
	return nil
}

func (m *responsesModel) request(ctx context.Context, in []*schema.Message, stream bool, opts ...model.Option) (*http.Response, responsesRequest, error) {
	if stream {
		ctx = withoutSingleGenerateDeadline(ctx)
	}
	response, plan, err := m.requestOnce(ctx, in, stream, opts...)
	if retry, ok := systemOrderRetry(ctx, err, in); ok {
		return m.requestOnce(ctx, retry, stream, opts...)
	}
	return response, plan, err
}

func (m *responsesModel) requestOnce(ctx context.Context, in []*schema.Message, stream bool, opts ...model.Option) (*http.Response, responsesRequest, error) {
	m.mu.RLock()
	bound := append([]*schema.ToolInfo(nil), m.tools...)
	m.mu.RUnlock()
	o := model.GetCommonOptions(&model.Options{Tools: bound}, opts...)
	specific := model.GetImplSpecificOptions(&responsesOptions{}, opts...)
	input, err := responsesInput(in)
	if err != nil {
		return nil, responsesRequest{}, err
	}
	tools, err := responsesTools(m.provider.BuiltinTools, o.Tools)
	if err != nil {
		return nil, responsesRequest{}, err
	}
	body := map[string]any{"model": strings.TrimSpace(m.provider.Model)}
	if option := responseJSONSchemaFrom(ctx); option != nil {
		if option.err != nil {
			return nil, responsesRequest{}, option.err
		}
		body["text"] = map[string]any{"format": option.format}
	}
	if observe, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle)); stream && observe != nil {
		body["tool_events"] = map[string]string{"version": "2"}
	}
	if o.Model != nil {
		body["model"] = *o.Model
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if o.MaxTokens != nil {
		body["max_output_tokens"] = *o.MaxTokens
	}
	if o.Temperature != nil {
		body["temperature"] = *o.Temperature
	}
	if o.TopP != nil {
		body["top_p"] = *o.TopP
	}
	if specific.reasoning != "" {
		reasoning := map[string]any{"effort": specific.reasoning}
		if specific.reasoning != config.ReasoningNone {
			reasoning["summary"] = "auto"
		}
		body["reasoning"] = reasoning
	}
	if o.ToolChoice != nil {
		choice := "auto"
		switch *o.ToolChoice {
		case schema.ToolChoiceForbidden:
			choice = "none"
		case schema.ToolChoiceForced:
			choice = "required"
		}
		body["tool_choice"] = choice
	}
	if len(o.AllowedToolNames) > 0 && (o.ToolChoice == nil || *o.ToolChoice != schema.ToolChoiceForbidden) {
		allowed := make([]map[string]any, 0, len(o.AllowedToolNames))
		for _, name := range o.AllowedToolNames {
			allowed = append(allowed, map[string]any{"type": "function", "name": name})
		}
		mode := "auto"
		if o.ToolChoice != nil && *o.ToolChoice == schema.ToolChoiceForced {
			mode = "required"
		}
		body["tool_choice"] = map[string]any{"type": "allowed_tools", "mode": mode, "tools": allowed}
	}
	return m.sendResponses(ctx, body, input, stream)
}

const minResponsesGzipBytes = 1024

func (m *responsesModel) postResponses(ctx context.Context, body map[string]any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("provider: responses request: %w", err)
	}
	var encoding string
	if len(raw) >= minResponsesGzipBytes && m.requestGzip != nil && m.requestGzip() {
		compressed, err := gzipResponsesBody(raw)
		if err != nil {
			return nil, fmt.Errorf("provider: compress responses request: %w", err)
		}
		if len(compressed) < len(raw) {
			raw, encoding = compressed, "gzip"
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(strings.TrimSpace(m.provider.BaseURL), "/")+"/responses", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	if key := strings.TrimSpace(m.provider.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		raw, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return nil, readErr
		}
		// Keep headers for the caller's refusal diagnostic. The body is
		// closed and must not be returned to the streaming consumer.
		return resp, responsesHTTPError(resp.StatusCode, resp.Status, raw)
	}
	return resp, nil
}

func gzipResponsesBody(raw []byte) ([]byte, error) {
	var compressed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(raw); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return compressed.Bytes(), nil
}

func (m *responsesModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	resp, plan, err := m.request(ctx, in, false, opts...)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var out responsesResponse
	if err = json.Unmarshal(raw, &out); err != nil {
		outcomeFor(ctx).malformedResponse(raw)
		return nil, &openai.RequestError{HTTPStatusCode: resp.StatusCode, HTTPStatus: resp.Status, Err: err}
	}
	outcomeFor(ctx).response("", out, responsesItem{})
	observer := newResponsesObserver(ctx)
	for _, item := range out.Output {
		observer.item(item)
	}
	msg, err := out.messageForFormat(responseJSONSchemaFrom(ctx) != nil)
	recordResponsesRejection(ctx, resp, err, false, responsesStopOnRejection)
	if err == nil {
		plan.remember(ctx, out)
	}
	return msg, err
}

func responsesHTTPError(status int, statusText string, raw []byte) error {
	var out struct {
		Error *openai.APIError `json:"error"`
	}
	err := json.Unmarshal(raw, &out)
	if err == nil && out.Error != nil {
		out.Error.HTTPStatusCode = status
		out.Error.HTTPStatus = statusText
		return out.Error
	}
	if err == nil {
		err = fmt.Errorf("model response has no error details")
	}
	return &openai.RequestError{HTTPStatusCode: status, HTTPStatus: statusText, Err: err}
}

func responsesTools(builtin []map[string]any, local []*schema.ToolInfo) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(builtin)+len(local))
	out = append(out, builtin...)
	for _, tool := range local {
		if tool == nil || strings.TrimSpace(tool.Name) == "" {
			return nil, fmt.Errorf("provider: responses function requires a name")
		}
		params, err := tool.ToJSONSchema()
		if err != nil {
			return nil, fmt.Errorf("provider: responses function %q schema: %w", tool.Name, err)
		}
		var parameters any = params
		if params == nil {
			parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		// Responses otherwise normalizes a schema into strict mode, changing
		// optional parameters of existing local functions into required ones.
		out = append(out, map[string]any{"type": "function", "name": tool.Name, "description": tool.Desc, "parameters": parameters, "strict": false})
	}
	return out, nil
}

type responsesObserver struct {
	ctx  context.Context
	seen map[string]bool
}

func newResponsesObserver(ctx context.Context) *responsesObserver {
	return &responsesObserver{ctx: ctx, seen: map[string]bool{}}
}

func (o *responsesObserver) item(item responsesItem) {
	switch item.Type {
	case "web_search_call", "file_search_call", "code_interpreter_call", "mcp_call":
	default:
		return
	}
	if item.ID == "" || item.Status == "" {
		return
	}
	key := item.ID + ":" + item.Status
	if o.seen[key] {
		return
	}
	o.seen[key] = true
	if fn, _ := o.ctx.Value(builtinToolObserverKey{}).(func(BuiltinToolEvent)); fn != nil {
		fn(BuiltinToolEvent{ID: item.ID, Type: item.Type, Status: item.Status, Action: item.Action, Details: append(json.RawMessage(nil), item.raw...)})
	}
}
