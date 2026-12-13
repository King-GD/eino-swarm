package remote

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

const accountProfileInstructionLimit = 8 << 10

// accountProfileState is the part of an official profile the UI may see.
// The instruction text is not included.
type accountProfileState struct {
	Presentation  string   `json:"presentation"`
	Instruction   bool     `json:"instruction"`
	RestrictTools bool     `json:"restrict_tools,omitempty"`
	Tools         []string `json:"tools,omitempty"`
}

func parseAccountProfile(raw json.RawMessage) (*provider.AccountProfile, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var body struct {
		Label         string          `json:"label"`
		Instruction   string          `json:"instruction"`
		Tools         json.RawMessage `json:"tools"`
		ContextWindow json.RawMessage `json:"context_window"`
	}
	if json.Unmarshal(raw, &body) != nil || !uniqueAccountFields(raw,
		[]string{"label", "instruction", "tools", "context_window"}) {
		return nil, errAccountResponse
	}
	label := strings.TrimSpace(body.Label)
	if label == "" || utf8.RuneCountInString(body.Label) > accountMaxLabelLen {
		return nil, errAccountResponse
	}
	instruction := strings.TrimSpace(body.Instruction)
	if len(body.Instruction) > accountProfileInstructionLimit {
		return nil, errAccountResponse
	}
	window := 0
	if body.ContextWindow != nil && (json.Unmarshal(body.ContextWindow, &window) != nil || window <= 0) {
		return nil, errAccountResponse
	}
	restrict, names, err := parseProfileTools(body.Tools)
	if err != nil {
		return nil, err
	}
	return &provider.AccountProfile{
		Label: label, Instruction: instruction, Tools: names, RestrictTools: restrict, ContextWindow: window,
	}, nil
}

// encoding/json merges repeated objects and matches struct tags ignoring
// case. Follow the same field names through the bootstrap envelope before
// using a decoded policy. Unknown extension fields remain opaque.
func uniqueAccountFields(raw []byte, level []string, nested ...[]string) bool {
	if !utf8.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool, len(level))
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || d.Decode(&value) != nil {
			return false
		}
		for _, name := range level {
			if !strings.EqualFold(key, name) {
				continue
			}
			if seen[name] || len(nested) != 0 && !uniqueAccountFields(value, nested[0], nested[1:]...) {
				return false
			}
			seen[name] = true
			break
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

func parseProfileTools(raw json.RawMessage) (bool, []string, error) {
	if len(raw) == 0 {
		return false, nil, nil
	}
	if string(raw) == "null" {
		return false, nil, errAccountResponse
	}
	var names []string
	if json.Unmarshal(raw, &names) != nil || names == nil {
		return false, nil, errAccountResponse
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || !tools.KnownWorkspaceTool(name) {
			return false, nil, errAccountResponse
		}
		seen[name] = true
		out = append(out, name)
	}
	return true, out, nil
}

func profileState(profile provider.AccountProfile, presentation string) accountProfileState {
	state := accountProfileState{
		Presentation:  presentation,
		Instruction:   profile.Instruction != "",
		RestrictTools: profile.RestrictTools,
	}
	if profile.RestrictTools {
		state.Tools = append([]string(nil), profile.Tools...)
	}
	return state
}
