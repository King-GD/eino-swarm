//go:build ignore

// This file is compiled into internal/provider only by the Work graph evaluator.
package provider

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// GraphQualityTransportReceipt identifies an actual model HTTP request and
// retains the model, known native reasoning effort, status and reported usage.
type GraphQualityTransportReceipt struct {
	Model                  string `json:"model"`
	ReasoningEffort        string `json:"reasoning_effort,omitempty"`
	Status                 int    `json:"http_status,omitempty"`
	Failure                string `json:"failure,omitempty"`
	ChatStreamIncludeUsage *bool  `json:"chat_stream_include_usage,omitempty"`
	InputTokens            *int   `json:"input_tokens,omitempty"`
	OutputTokens           *int   `json:"output_tokens,omitempty"`
}

var graphQualityTransport struct {
	sync.Mutex
	receipts []GraphQualityTransportReceipt
}

func GraphQualityTransportReceipts() []GraphQualityTransportReceipt {
	graphQualityTransport.Lock()
	defer graphQualityTransport.Unlock()
	return append([]GraphQualityTransportReceipt{}, graphQualityTransport.receipts...)
}

const graphQualityMaxUsageBody = 20 << 20

func graphQualityDecodeRequest(req *http.Request, target any) error {
	if req.GetBody == nil {
		return errors.New("model request body cannot be observed")
	}
	copy, err := req.GetBody()
	if err != nil {
		return err
	}
	defer copy.Close()
	var body io.Reader = copy
	if strings.EqualFold(req.Header.Get("Content-Encoding"), "gzip") {
		decoded, err := gzip.NewReader(copy)
		if err != nil {
			return err
		}
		defer decoded.Close()
		body = decoded
	}
	return json.NewDecoder(io.LimitReader(body, graphQualityMaxUsageBody)).Decode(target)
}

func graphQualityRequestIdentity(req *http.Request, chat bool) (string, string) {
	var record struct {
		Model      string          `json:"model"`
		ChatEffort json.RawMessage `json:"reasoning_effort"`
		Reasoning  json.RawMessage `json:"reasoning"`
	}
	if graphQualityDecodeRequest(req, &record) != nil {
		return "", ""
	}
	raw := record.ChatEffort
	if !chat {
		var reasoning struct {
			Effort json.RawMessage `json:"effort"`
		}
		if json.Unmarshal(record.Reasoning, &reasoning) != nil {
			return record.Model, ""
		}
		raw = reasoning.Effort
	}
	var effort string
	if json.Unmarshal(raw, &effort) != nil {
		return record.Model, ""
	}
	switch effort {
	case config.ReasoningNone, config.ReasoningLow, config.ReasoningMedium, config.ReasoningHigh:
		return record.Model, effort
	default:
		return record.Model, ""
	}
}

// graphQualityChatUsage opts both evaluation arms into standard usage frames.
// Only a streaming Chat Completions body with a missing or false flag changes.
func graphQualityChatUsage(req *http.Request) (*http.Request, *bool) {
	var request map[string]json.RawMessage
	if graphQualityDecodeRequest(req, &request) != nil || !bytes.Equal(request["stream"], []byte("true")) {
		return req, nil
	}
	var options map[string]json.RawMessage
	raw := request["stream_options"]
	if len(raw) != 0 && json.Unmarshal(raw, &options) != nil {
		return req, nil
	}
	if options == nil {
		options = make(map[string]json.RawMessage)
	}
	var original *bool
	if flag := options["include_usage"]; len(flag) != 0 && json.Unmarshal(flag, &original) != nil {
		return req, nil
	}
	if original != nil && *original {
		return req, original
	}
	options["include_usage"] = json.RawMessage("true")
	encodedOptions, err := json.Marshal(options)
	if err != nil {
		return req, original
	}
	request["stream_options"] = encodedOptions
	payload, err := json.Marshal(request)
	if err != nil {
		return req, original
	}
	if strings.EqualFold(req.Header.Get("Content-Encoding"), "gzip") {
		payload, err = gzipResponsesBody(payload)
		if err != nil {
			return req, original
		}
	}
	target := req.Clone(req.Context())
	target.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(payload)), nil }
	target.Body, _ = target.GetBody()
	target.ContentLength = int64(len(payload))
	if target.Header.Get("Content-Length") != "" {
		target.Header.Set("Content-Length", strconv.Itoa(len(payload)))
	}
	if req.Body != nil {
		_ = req.Body.Close()
	}
	enabled := true
	return target, &enabled
}

func graphQualityRoundTrip(base http.RoundTripper, req *http.Request) (*http.Response, error) {
	path := strings.TrimRight(req.URL.Path, "/")
	chat := strings.HasSuffix(path, "/chat/completions")
	if req.Method != http.MethodPost || (!chat && !strings.HasSuffix(path, "/responses")) {
		return base.RoundTrip(req)
	}
	receipt := GraphQualityTransportReceipt{}
	if chat {
		req, receipt.ChatStreamIncludeUsage = graphQualityChatUsage(req)
	}
	receipt.Model, receipt.ReasoningEffort = graphQualityRequestIdentity(req, chat)
	resp, err := base.RoundTrip(req)
	switch {
	case resp != nil:
		receipt.Status = resp.StatusCode
	case req.Context().Err() == nil && (errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED)):
		receipt.Failure = "pre_response_disconnect"
	default:
		receipt.Failure = "unclassified"
	}
	graphQualityTransport.Lock()
	index := len(graphQualityTransport.receipts)
	graphQualityTransport.receipts = append(graphQualityTransport.receipts, receipt)
	graphQualityTransport.Unlock()
	if resp != nil && resp.Body != nil {
		resp.Body = &graphQualityUsageBody{ReadCloser: resp.Body, index: index,
			stream: strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")}
	}
	return resp, err
}

// graphQualityUsageBody observes only bytes already delivered to the consumer.
// It returns the original reads and close result and never drains the response.
type graphQualityUsageBody struct {
	io.ReadCloser
	mu      sync.Mutex
	index   int
	stream  bool
	stopped bool
	pending []byte
	frame   []byte
}

func (body *graphQualityUsageBody) Read(buffer []byte) (int, error) {
	count, err := body.ReadCloser.Read(buffer)
	body.mu.Lock()
	defer body.mu.Unlock()
	if !body.stopped && count != 0 {
		if body.stream {
			body.observeStream(buffer[:count])
		} else if len(body.pending)+count <= graphQualityMaxUsageBody {
			body.pending = append(body.pending, buffer[:count]...)
		} else {
			body.stop()
		}
	}
	if err == io.EOF {
		body.finish()
	}
	return count, err
}

func (body *graphQualityUsageBody) Close() error {
	err := body.ReadCloser.Close()
	body.mu.Lock()
	defer body.mu.Unlock()
	body.finish()
	return err
}

func (body *graphQualityUsageBody) stop() {
	body.pending, body.frame, body.stopped = nil, nil, true
}

func (body *graphQualityUsageBody) finish() {
	if !body.stopped && !body.stream {
		body.observeJSON(body.pending)
	}
	body.stop()
}

func (body *graphQualityUsageBody) observeStream(data []byte) {
	for len(data) != 0 && !body.stopped {
		line, rest, complete := bytes.Cut(data, []byte("\n"))
		if len(body.pending)+len(line) > graphQualityMaxUsageBody {
			body.stop()
			return
		}
		body.pending = append(body.pending, line...)
		if !complete {
			return
		}
		body.observeLine(bytes.TrimSuffix(body.pending, []byte("\r")))
		body.pending = body.pending[:0]
		data = rest
	}
}

func (body *graphQualityUsageBody) observeLine(line []byte) {
	if len(line) == 0 {
		if bytes.Equal(bytes.TrimSpace(body.frame), []byte("[DONE]")) {
			body.stop()
			return
		}
		body.observeJSON(body.frame)
		body.frame = body.frame[:0]
		return
	}
	data, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return
	}
	data = bytes.TrimPrefix(data, []byte(" "))
	if len(body.frame)+len(data)+1 > graphQualityMaxUsageBody {
		body.stop()
		return
	}
	body.frame = append(body.frame, data...)
	body.frame = append(body.frame, '\n')
}

type graphQualityWireUsage struct {
	Prompt     json.RawMessage `json:"prompt_tokens"`
	Completion json.RawMessage `json:"completion_tokens"`
	Input      json.RawMessage `json:"input_tokens"`
	Output     json.RawMessage `json:"output_tokens"`
}

func graphQualityUsageValue(first, second json.RawMessage) *int {
	var a, b *int
	if len(first) != 0 && json.Unmarshal(first, &a) != nil {
		return nil
	}
	if len(second) != 0 && json.Unmarshal(second, &b) != nil {
		return nil
	}
	switch {
	case a != nil && *a < 0, b != nil && *b < 0, a != nil && b != nil && *a != *b:
		return nil
	case a != nil:
		return a
	default:
		return b
	}
}

func (body *graphQualityUsageBody) observeJSON(data []byte) {
	var value struct {
		Type     string                 `json:"type"`
		Usage    *graphQualityWireUsage `json:"usage"`
		Response *struct {
			Status string                 `json:"status"`
			Usage  *graphQualityWireUsage `json:"usage"`
		} `json:"response"`
	}
	if len(data) == 0 || json.Unmarshal(data, &value) != nil {
		return
	}
	usage := value.Usage
	if value.Response != nil && value.Response.Usage != nil &&
		(!body.stream || graphQualityTerminalResponse(value.Type, value.Response.Status)) {
		usage = value.Response.Usage
	}
	if usage == nil {
		return
	}
	input := graphQualityUsageValue(usage.Input, usage.Prompt)
	output := graphQualityUsageValue(usage.Output, usage.Completion)
	graphQualityTransport.Lock()
	defer graphQualityTransport.Unlock()
	receipt := &graphQualityTransport.receipts[body.index]
	if input != nil {
		receipt.InputTokens = input
	}
	if output != nil {
		receipt.OutputTokens = output
	}
}

func graphQualityTerminalResponse(event, status string) bool {
	switch event {
	case "response.completed", "response.failed", "response.incomplete", "response.cancelled":
		return true
	case "":
		return status == "" || status == "completed" || status == "failed" || status == "incomplete" || status == "cancelled"
	default:
		return false
	}
}
