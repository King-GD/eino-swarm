package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The model boundary can add a graph citation. The underlying completion
// and the only excerpt allowed by these single-sentence fixtures must agree.
func matchesPeerCompletion(results []string, answer string) bool {
	if len(results) != 1 || answer == "" {
		return false
	}
	if results[0] == answer {
		return true
	}
	annotation, body, found := strings.Cut(results[0], "\n\n")
	if !found || body != answer {
		return false
	}
	header, passage, present := strings.Cut(annotation, "\n")
	var ref int64
	if _, err := fmt.Sscanf(header, "Graph source ref: %d", &ref); err != nil || ref <= 0 || header != fmt.Sprintf("Graph source ref: %d", ref) {
		return false
	}
	if !present {
		return true
	}
	raw, ok := strings.CutPrefix(passage, "Graph source passages: ")
	var choices []store.GraphCitationPassage
	if !ok || json.Unmarshal([]byte(raw), &choices) != nil || len(choices) != 1 {
		return false
	}
	id := choices[0].ID
	selector, ok := strings.CutPrefix(id, fmt.Sprintf("%d:p_", ref))
	if !ok || !peerPassageSelector.MatchString(selector) {
		return false
	}
	// Match the encoder's exact fields. No extra labels, duplicate keys,
	// hidden source material or altered excerpts may be accepted.
	expected, err := json.Marshal([]store.GraphCitationPassage{{ID: id, Text: answer}})
	return err == nil && raw == string(expected)
}

// The model may see a short turn-local alias or the full store selector.
var peerPassageSelector = regexp.MustCompile(`^([0-9]{9}|[a-zA-Z0-9_-]{16})$`)

func TestPeerCompletionRequiresOneUnchangedResultAndMatchingSource(t *testing.T) {
	const answer = "Saved."
	const raw = "Graph source ref: 7\nGraph source passages: " +
		`[{"passage":"7:p_0123456789abcdef","text":"Saved."}]` + "\n\n" + answer
	if !matchesPeerCompletion([]string{raw}, answer) {
		t.Fatal("full passage selector rejected")
	}
	for name, results := range map[string][]string{
		"absent":            nil,
		"extra result":      {answer, answer},
		"changed answer":    {raw + " detail"},
		"missing reference": {"\n\n" + answer},
		"zero reference":    {"Graph source ref: 0\n\n" + answer},
		"extra header":      {"Graph source ref: 7 more\n\n" + answer},
		"wrong reference":   {strings.Replace(raw, "7:p_", "8:p_", 1)},
		"invalid selector":  {strings.Replace(raw, "0123456789abcdef", "123ab", 1)},
		"changed passage":   {strings.Replace(raw, answer, "Other.", 1)},
		"extra field":       {strings.Replace(raw, `"text":`, `"note":"extra","text":`, 1)},
		"duplicate key":     {strings.Replace(raw, `"text":`, `"text":"other","text":`, 1)},
		"unexpected label":  {strings.Replace(raw, `"}]`, `","label":"detail"}]`, 1)},
		"extra passage":     {strings.Replace(raw, "}]", "},{}]", 1)},
		"invalid JSON":      {strings.Replace(raw, "}]", "", 1)},
	} {
		if matchesPeerCompletion(results, answer) {
			t.Errorf("unexpectedly accepted %s", name)
		}
	}
}

// Exercise the same model handler used by the optional two-engine and native
// phone fixtures, even when no isolated Gateway is running.
func TestPhoneContinuationAcceptsChildAnswerWithOptionalCitation(t *testing.T) {
	model := fixturePeerContinuationModel(t, "", peerContinuationSource{})
	defer model.Close()
	passage, err := json.Marshal([]store.GraphCitationPassage{{ID: "41:p_003425876", Text: peerChildAnswer}})
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{
		"",
		"Graph source ref: 41\n\n",
		"Graph source ref: 41\nGraph source passages: " + string(passage) + "\n\n",
	} {
		request := map[string]any{
			"messages": []map[string]string{
				{"role": "user", "content": nativePeerPrompt},
				{"role": "tool", "content": prefix + peerChildAnswer},
			},
			"tools": []map[string]any{
				{"function": map[string]any{"name": "spawn_agent"}},
				{"function": map[string]any{"name": "continue_desktop_task", "parameters": map[string]any{
					"properties": map[string]any{"request": map[string]string{"type": "string"}},
					"required":   []string{"request"},
				}}},
			},
		}
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := model.Client().Post(model.URL+"/chat/completions", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Choices []struct{ Message struct{ Content string } }
		}
		err = json.NewDecoder(resp.Body).Decode(&reply)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || err != nil || len(reply.Choices) != 1 || reply.Choices[0].Message.Content != peerResultAnswer {
			t.Errorf("manager completion with %d annotation bytes: HTTP %d, decode %v", len(prefix), resp.StatusCode, err)
		}
	}
}
