package store

import (
	"encoding/json"
	"testing"
)

// Refusals can be delivered as successful tool calls. Check both the
// top-level indicators and real data that happens to contain a similar key.
func TestToolResultRefusalSurvivesFieldOrderAndMixedTypes(t *testing.T) {
	for _, body := range []string{
		" Error: read failed", "ERROR: service unavailable",
		`{"ok":false,"ok":true}`, `{"Success":true,"success":false}`,
		`{"status":403,"success":false}`, `{"ok":false,"exit_code":"unknown"}`,
		`{"completed":false}`, `{"done":false}`, `{"Failed":true}`,
		`{"is_error":true}`, `{"isError":true}`, `{"exit_code":-1}`, `{"exit_status":1}`,
		`{"error":[]}`, `{"error":"details"}`, `{"error":{"code":"unavailable"}}`,
		`{"status":"In Progress"}`, `{"status":"denied"}`, `{"status":"timed-out"}`,
		`{"status":"REFUSED"}`, `{"status":"rejected"}`,
		`{"ok":false,"truncated":`, `{"\u006fk":false}`,
	} {
		if !ToolResultCannotSettle(body) {
			t.Errorf("missed refusal %q", body)
		}
	}
	for _, body := range []string{
		"", "non-JSON output", "An error: was recorded", "{example}", `{"next":`,
		`{"ok":true,"exit_code":0,"error":null}`, `{"exit_status":0,"error":0}`,
		`{"error":false,"success":true,"status":"exited"}`, `{"status":200,"error":""}`,
		`{"output":{"success":false},"status":"done"}`, `{"rows":[{"error":"pending"}]}`,
		`{"result":"{\"ok\":false}"}`, `[{"ok":false}]`,
	} {
		if ToolResultCannotSettle(body) {
			t.Errorf("mistook data for a refusal %q", body)
		}
	}
}

// Provider output can be a string even when the surrounding details
// object is structured. The semantic and hosted readers must agree.
func TestToolResultStatusAlsoAppliesToSemanticAndHostedOutput(t *testing.T) {
	for _, body := range []string{
		`{"ok":false,"text":"Catalog export finished","status":409}`,
		`{"status":"refused","text":"Catalog export finished"}`,
		`{"success":false,"success":true,"text":"Catalog export finished"}`,
		`{"failed":true,"text":"Catalog export finished"}`,
		`error: unavailable`,
		`in progress`,
		`completed`,
		`{"ok":true,"text":"Catalog export finished"}`,
	} {
		want := body == `{"ok":true,"text":"Catalog export finished"}`
		if GraphSemanticSubstantiveToolText(body) != want {
			t.Errorf("semantic citation of %s", body)
		}
		details, err := json.Marshal(map[string]string{"output": body})
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"mcp_call", "file_search_call", "code_interpreter_call"} {
			text, _, ok := hostedCallCitationBody(kind, details)
			if ok != want || ok && text != body {
				t.Errorf("%s evidence accepted=%t %s", kind, ok, body)
			}
		}
	}
}
