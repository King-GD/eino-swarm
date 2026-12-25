package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	openai "github.com/meguminnnnnnnnn/go-openai"
)

type responsesEvent struct {
	Type        string            `json:"type"`
	Delta       string            `json:"delta"`
	Arguments   string            `json:"arguments"`
	OutputIndex int               `json:"output_index"`
	ItemID      string            `json:"item_id"`
	CallID      string            `json:"call_id"`
	Name        string            `json:"name"`
	Item        responsesItem     `json:"item"`
	Response    responsesResponse `json:"response"`
	Error       *openai.APIError  `json:"error"`
	Message     string            `json:"message"`
	Code        string            `json:"code"`
}

type responsesStreamState struct {
	text         string
	reasoning    string
	calls        map[int]*responsesFunction
	observer     *responsesObserver
	outcome      *callOutcome
	gatewayTools *gatewayToolStream
	send         func(*schema.Message) bool
	complete     func(responsesResponse)
	terminal     bool
	structured   bool
	refused      bool
}

func (m *responsesModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	resp, plan, err := m.request(ctx, in, true, opts...)
	if err != nil {
		return nil, err
	}
	sr, sw := schema.Pipe[*schema.Message](streamRelayBuffer)
	go func() {
		defer resp.Body.Close()
		defer sw.Close()
		state := &responsesStreamState{
			calls: map[int]*responsesFunction{}, observer: newResponsesObserver(ctx),
			outcome:      outcomeFor(ctx),
			gatewayTools: newGatewayToolStream(ctx, streamRequestID(resp.Header)),
			send:         func(msg *schema.Message) bool { return sw.Send(msg, nil) },
			complete:     func(response responsesResponse) { plan.remember(ctx, response) },
			structured:   responseJSONSchemaFrom(ctx) != nil,
		}
		err := readResponsesStream(resp, state)
		recordResponsesRejection(ctx, resp, err, false, responsesStopOnRejection)
		// A decoded terminal frame or witnessed wire reset wins a late Stop.
		if cancelErr := ctx.Err(); cancelErr != nil && !state.terminal && !IsPeerHTTP2InternalReset(err) {
			err = cancelErr
		} else if err != nil && !errors.Is(err, errResponsesReaderClosed) {
			err = state.gatewayTools.markFailure(err, state.terminal)
		}
		if err != nil && !errors.Is(err, errResponsesReaderClosed) {
			sw.Send(nil, err)
		}
	}()
	return sr, nil
}

var errResponsesReaderClosed = errors.New("responses reader closed")

func readResponsesStream(resp *http.Response, state *responsesStreamState) error {
	reader := bufio.NewReader(resp.Body)
	var data []string
	eventType := ""
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			// ReadString returns an unfinished line with a read failure.
			// Parsing that fragment would turn a transport error into invalid JSON.
			return readErr
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
		if line != "" && readErr == nil {
			continue
		}
		raw, frameType := strings.Join(data, "\n"), eventType
		data, eventType = nil, ""
		switch {
		case strings.TrimSpace(raw) == "":
			// The Gateway can forward empty-data heartbeats from its source.
			// Empty frames carry no model event or event name into the next frame.
		case frameType == gatewayToolEventType:
			state.gatewayTools.noteReasoning(state.reasoning)
			state.gatewayTools.accept(raw)
		default:
			if raw == "[DONE]" {
				return io.ErrUnexpectedEOF
			}
			var event responsesEvent
			if err := json.Unmarshal([]byte(raw), &event); err != nil {
				state.outcome.malformedResponse([]byte(raw))
				return &openai.RequestError{HTTPStatusCode: resp.StatusCode, HTTPStatus: resp.Status, Err: err}
			}
			if event.Type == "" {
				event.Type = frameType
			}
			done, err := state.event(event)
			if err != nil || done {
				return err
			}
		}
		if readErr != nil {
			return io.ErrUnexpectedEOF
		}
	}
}

func (s *responsesStreamState) emit(msg *schema.Message) error {
	msg.Role = schema.Assistant
	if s.send(msg) {
		return errResponsesReaderClosed
	}
	return nil
}

func (s *responsesStreamState) event(e responsesEvent) (bool, error) {
	s.outcome.response(e.Type, e.Response, e.Item)
	switch e.Type {
	case "response.output_text.delta", "response.refusal.delta":
		if s.structured && e.Type == "response.refusal.delta" {
			s.refused = true
			return false, nil
		}
		s.text += e.Delta
		return false, s.emit(&schema.Message{Content: e.Delta})
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		s.reasoning += e.Delta
		return false, s.emit(&schema.Message{ReasoningContent: e.Delta})
	case "response.output_item.added", "response.output_item.done":
		s.observer.item(e.Item)
		if e.Item.Type == "function_call" {
			return false, s.function(e.OutputIndex, e.Item, e.Type == "response.output_item.done")
		}
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		call, ok := s.calls[e.OutputIndex]
		if !ok {
			return false, fmt.Errorf("provider: responses function arguments arrived before its call")
		}
		if !call.bindIdentity(e.ItemID, e.CallID, e.Name) {
			return false, errResponsesIdentity
		}
		if e.Type == "response.function_call_arguments.done" {
			return false, s.function(e.OutputIndex, responsesItem{ID: e.ItemID, CallID: call.ID, Name: call.Function.Name, Arguments: e.Arguments}, true)
		}
		if call.done {
			return false, errResponsesDisagreement
		}
		call.Function.Arguments += e.Delta
		index := e.OutputIndex
		return false, s.emit(&schema.Message{ToolCalls: []schema.ToolCall{{Index: &index, Function: schema.FunctionCall{Arguments: e.Delta}}}})
	case "response.completed":
		out, err := e.Response.messageForFormat(s.structured)
		if err != nil {
			// The nested result can still report an explicit failed or
			// incomplete terminal even under a contradictory event name.
			var refused *ResponseJSONSchemaRefusedError
			s.terminal = errors.As(err, &refused) || e.Response.Error != nil || e.Response.Status == "failed" ||
				e.Response.Status == "incomplete" || e.Response.Status == "cancelled"
			return true, err
		}
		if s.refused {
			s.terminal = true
			return true, &ResponseJSONSchemaRefusedError{}
		}
		for _, item := range e.Response.Output {
			s.observer.item(item)
		}
		out.Content, err = responsesRemaining(s.text, out.Content)
		if err != nil {
			return true, err
		}
		out.ReasoningContent, err = responsesRemaining(s.reasoning, out.ReasoningContent)
		if err != nil {
			return true, err
		}
		if err := s.finishFunctions(e.Response.Output, out); err != nil {
			return true, err
		}
		s.terminal = true
		if s.complete != nil {
			s.complete(e.Response)
		}
		return true, s.emit(out)
	case "response.failed", "response.incomplete", "response.cancelled":
		s.terminal = true
		for _, item := range e.Response.Output {
			s.observer.item(item)
		}
		e.Response.Status = strings.TrimPrefix(e.Type, "response.")
		return true, e.Response.failure()
	case "error":
		s.terminal = true
		if e.Error != nil {
			return true, e.Error
		}
		return true, &openai.APIError{Code: e.Code, Message: e.Message, Type: "response_error"}
	}
	return false, nil
}

var errResponsesDisagreement = errors.New("provider: responses completed output disagrees with streamed deltas")

func responsesRemaining(sent, full string) (string, error) {
	if !strings.HasPrefix(full, sent) {
		return "", errResponsesDisagreement
	}
	return strings.TrimPrefix(full, sent), nil
}
