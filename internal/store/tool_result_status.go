package store

import (
	"encoding/json"
	"slices"
	"strings"
)

// ToolResultCannotSettle reports explicit failure or incomplete execution
// in a tool result, even when the transport succeeded. The original result
// remains diagnostic context. Absence of a refusal does not prove success.
func ToolResultCannotSettle(body string) bool {
	text := strings.TrimSpace(body)
	if len(text) >= len("error:") && strings.EqualFold(text[:len("error:")], "error:") {
		return true
	}
	if !strings.HasPrefix(text, "{") {
		return false
	}

	// Inspect each top-level field independently. A second success flag or
	// an unrelated field with a different type must not hide an earlier
	// refusal. Nested fields and quoted JSON can be ordinary source data.
	dec := json.NewDecoder(strings.NewReader(text))
	_, _ = dec.Token() // opening brace
	var value json.RawMessage
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || dec.Decode(&value) != nil {
			break
		}
		if refusalField(strings.ToLower(key), value) {
			return true
		}
	}
	return false
}

func refusalField(key string, value json.RawMessage) bool {
	switch key {
	case "ok", "success", "done", "completed":
		return string(value) == "false"
	case "failed", "iserror", "is_error":
		return string(value) == "true"
	case "exit_code", "exit_status":
		var n int
		return json.Unmarshal(value, &n) == nil && n != 0
	case "status":
		var text string
		return json.Unmarshal(value, &text) == nil && unfinishedToolStatus(text)
	case "error":
		switch string(value) {
		case "", "null", `""`, "false", "0":
			return false
		default:
			return true
		}
	}
	return false
}

var unfinishedToolStatuses = []string{
	"error", "failed", "denied", "rejected", "refused", "cancelled", "canceled", "pending", "running", "unknown", "timed_out", "stalled", "cleanup_failed",
	"in_progress", "partial", "incomplete", "started", "queued", "blocked", "aborted", "timeout",
}

func unfinishedToolStatus(status string) bool {
	status = strings.ToLower(strings.TrimSpace(status))
	status = strings.ReplaceAll(strings.ReplaceAll(status, "-", "_"), " ", "_")
	return slices.Contains(unfinishedToolStatuses, status)
}
