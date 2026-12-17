package provider

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

// Observe the Chat envelope before SDK decoding (including fields it can
// ignore). Never scan quoted assistant prose or reinterpret it as a call.
type chatSignals struct {
	Tools  json.RawMessage `json:"tool_calls"`
	Legacy json.RawMessage `json:"function_call"`
}

func (s chatSignals) present() bool {
	calls := bytes.TrimSpace(s.Tools)
	if len(calls) > 0 && !bytes.Equal(calls, []byte("null")) &&
		!(calls[0] == '[' && len(calls) > 1 && len(bytes.TrimSpace(calls[1:len(calls)-1])) == 0) {
		return true
	}
	return len(s.Legacy) > 0 && !bytes.Equal(s.Legacy, []byte("null"))
}

func (o *callOutcome) chat(raw []byte) {
	var body struct {
		Choices []struct {
			Finish  string      `json:"finish_reason"`
			Message chatSignals `json:"message"`
			Delta   chatSignals `json:"delta"`
		} `json:"choices"`
	}
	// Common text-only deltas do not need a second JSON decode.
	if !bytes.Contains(raw, []byte("tool_calls")) && !bytes.Contains(raw, []byte("function_call")) && !bytes.Contains(raw, []byte("finish_reason")) && !bytes.Contains(raw, []byte(`\u`)) {
		return
	}
	err := json.Unmarshal(raw, &body)
	o.mu.Lock()
	defer o.mu.Unlock()
	if err != nil {
		o.unknown = true
	}
	for i, c := range body.Choices {
		o.observed = true
		if i == 0 && c.Finish != "" {
			o.finish = terminalReason(c.Finish)
		}
		o.raw = o.raw || c.Message.present() || c.Delta.present()
	}
}

// Only fragmented data lines and non-streamed Chat JSON need temporary
// storage. Exceeding the inspection bound must not affect SDK delivery.
const chatObservationLimit = 1 << 20

type chatObservation struct {
	outcome *callOutcome
	data    []byte
	skipped bool
}

func (c *chatObservation) feed(part []byte, more, stream bool) {
	if c.outcome == nil {
		return
	}
	if !c.skipped && len(c.data)+len(part) > chatObservationLimit {
		c.skipped = true
		c.data = nil
		c.outcome.mu.Lock()
		c.outcome.unknown = true
		c.outcome.mu.Unlock()
	}
	if c.skipped {
		c.skipped = more
		return
	}
	if more {
		c.data = append(c.data, part...)
		return
	}
	if len(c.data) > 0 {
		part = append(c.data, part...)
		c.data = nil
	}
	if stream {
		var ok bool
		part, ok = bytes.CutPrefix(bytes.TrimSpace(part), []byte("data:"))
		if !ok {
			return
		}
	}
	c.outcome.chat(part)
}

type chatJSONBody struct {
	io.ReadCloser
	chatObservation
	mu sync.Mutex
}

func (b *chatJSONBody) Read(p []byte) (int, error) {
	// Keep the potentially blocking transport read outside the observer lock.
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	b.feed(p[:n], true, false)
	b.mu.Unlock()
	return n, err
}

func (b *chatJSONBody) Close() error {
	b.mu.Lock()
	b.feed(nil, false, false)
	b.outcome = nil
	b.mu.Unlock()
	return b.ReadCloser.Close()
}

func (o *callOutcome) observeHTTP(req *http.Request, resp *http.Response) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.requestID = streamRequestID(resp.Header)
	o.mu.Unlock()
	if req.Context().Value(chatStreamKey{}) == false && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body = &chatJSONBody{ReadCloser: resp.Body, chatObservation: chatObservation{outcome: o}}
	}
}
