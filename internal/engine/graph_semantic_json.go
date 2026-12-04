package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const KindGraphEnrichmentParse = "graph_enrichment_parse"

type graphJSONDiagnostic struct {
	Reason        string `json:"reason"`
	Format        string `json:"format"`
	Bytes         int    `json:"bytes"`
	Offset        int64  `json:"offset,omitempty"`
	Reasoning     bool   `json:"reasoning_prefix,omitempty"`
	ResultWrapper bool   `json:"result_wrapper,omitempty"`
}

func (d *graphJSONDiagnostic) Error() string {
	return fmt.Sprintf("response parse %s (%s, %d bytes, offset %d)", d.Reason, d.Format, d.Bytes, d.Offset)
}

func (e *Engine) recordGraphParseFailure(turn *store.Turn, stage string, err error) {
	var diagnostic *graphJSONDiagnostic
	if !errors.As(err, &diagnostic) {
		return
	}
	body, _ := json.Marshal(struct {
		Stage string `json:"stage"`
		*graphJSONDiagnostic
	}{stage, diagnostic})
	e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindGraphEnrichmentParse, Text: string(body)})
}

// decodeGraphJSON accepts a bounded set of whole-response envelopes. It
// never searches for a JSON substring inside prose or repairs partial JSON.
func decodeGraphJSON(content, field string, value any) error {
	d := &graphJSONDiagnostic{Bytes: len(content), Format: "plain"}
	payload, err := d.unwrap(content)
	if err != nil {
		return err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return d.jsonError(err)
	}
	if err := d.uniqueKeys(json.NewDecoder(bytes.NewReader(payload)), 0); err != nil {
		return err
	}
	if result, ok := envelope["result"]; ok {
		if len(envelope) != 1 || len(result) == 0 || result[0] != '{' {
			return d.fail("invalid_result_wrapper")
		}
		d.ResultWrapper = true
		payload = result
		envelope = nil
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return d.jsonError(err)
		}
	}
	for key := range envelope {
		if key != field {
			return d.fail("unknown_field")
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return d.jsonError(err)
	}
	return nil
}

func (d *graphJSONDiagnostic) unwrap(content string) ([]byte, error) {
	if !utf8.ValidString(content) {
		return nil, d.fail("invalid_utf8")
	}
	content = strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if opening, ok := strings.CutPrefix(content, "<think>"); ok {
		d.Reasoning = true
		reasoning, rest, closed := strings.Cut(opening, "</think>")
		if !closed || strings.Contains(reasoning, "<think>") {
			return nil, d.fail("invalid_reasoning_wrapper")
		}
		content = strings.TrimSpace(rest)
	}
	if fenced, ok := strings.CutPrefix(content, "```"); ok {
		d.Format = "fence"
		line, rest, newline := strings.Cut(fenced, "\n")
		if newline && (strings.TrimSpace(line) == "" || strings.EqualFold(strings.TrimSpace(line), "json")) {
			before, found := strings.CutSuffix(rest, "```")
			if !found || !strings.HasSuffix(strings.TrimRight(before, "\r\t "), "\n") {
				return nil, d.fail("invalid_fence")
			}
			content = strings.TrimSpace(before)
		} else {
			// Keep the compact form used by some samplers: ```json{...}```.
			if len(fenced) < len("json") || !strings.EqualFold(fenced[:len("json")], "json") {
				return nil, d.fail("invalid_fence")
			}
			before, found := strings.CutSuffix(fenced[len("json"):], "```")
			if !found {
				return nil, d.fail("invalid_fence")
			}
			content = strings.TrimSpace(before)
		}
	}
	if content == "" {
		return nil, d.fail("empty_response")
	}
	if content[0] != '{' {
		return nil, d.fail("expected_object")
	}
	return []byte(content), nil
}

func (d *graphJSONDiagnostic) fail(reason string) error {
	d.Reason = reason
	return d
}

func (d *graphJSONDiagnostic) jsonError(err error) error {
	var syntax *json.SyntaxError
	var mismatch *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		d.Offset = syntax.Offset
		switch {
		case strings.Contains(syntax.Error(), "unexpected end of JSON input"):
			return d.fail("incomplete_json")
		case strings.HasSuffix(syntax.Error(), "after top-level value"):
			return d.fail("trailing_content")
		default:
			return d.fail("json_syntax")
		}
	case errors.As(err, &mismatch):
		d.Offset = mismatch.Offset
		return d.fail("wrong_field_type")
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return d.fail("incomplete_json")
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return d.fail("unknown_field")
	default:
		return d.fail("invalid_json")
	}
}

// encoding/json otherwise silently uses the last value for duplicate keys.
func (d *graphJSONDiagnostic) uniqueKeys(decoder *json.Decoder, depth int) error {
	if depth > 64 {
		return d.fail("nesting_limit")
	}
	token, err := decoder.Token()
	if err != nil {
		return d.jsonError(err)
	}
	delim, nested := token.(json.Delim)
	if !nested {
		return nil
	}
	seen := map[string]bool{}
	for decoder.More() {
		if delim == '{' {
			key, err := decoder.Token()
			if err != nil {
				return d.jsonError(err)
			}
			name := strings.ToLower(key.(string))
			if seen[name] {
				d.Offset = decoder.InputOffset()
				return d.fail("duplicate_key")
			}
			seen[name] = true
		}
		if err := d.uniqueKeys(decoder, depth+1); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return d.jsonError(err)
	}
	return nil
}
