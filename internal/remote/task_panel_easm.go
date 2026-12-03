package remote

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/panelplugins/easm"
	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

// projectEASMPanel serves a stored portrait in the contract the calling phone
// understands. A client never receives a schema newer than its bundle: fields
// introduced later are removed instead of being handed to an older renderer.
func projectEASMPanel(panel taskpanel.Panel, change *taskpanel.Change, version string) (taskpanel.Panel, *taskpanel.Change, error) {
	published, err := easm.PanelVersions()
	if err != nil {
		return taskpanel.Panel{}, nil, err
	}
	stored, ok := publishedVersion(published, panel.PluginVersion)
	if !ok || !taskpanel.DefinitionsMatch(panel.Definition, stored) {
		return taskpanel.Panel{}, nil, fmt.Errorf("unknown EASM panel definition")
	}
	target := easm.ClientVersion(panel.PluginVersion, version)
	if target == panel.PluginVersion {
		return panel, change, nil
	}
	definition, ok := publishedVersion(published, target)
	if !ok {
		return taskpanel.Panel{}, nil, fmt.Errorf("unknown EASM panel definition")
	}
	state, err := projectEASMState(panel, definition)
	if err != nil {
		return taskpanel.Panel{}, nil, err
	}
	panel.Definition, panel.PluginVersion, panel.State = definition, definition.Version, state
	// A patch from the newer definition may refer to fields this one lacks.
	return panel, nil, nil
}

func publishedVersion(published []taskpanel.Definition, version string) (taskpanel.Definition, bool) {
	for _, definition := range published {
		if definition.Version == version {
			return definition, true
		}
	}
	return taskpanel.Definition{}, false
}

// A downgrade is a read-only projection. Validate the pinned source shape
// before walking it, and retain number literals when re-encoding old fields.
func projectEASMState(panel taskpanel.Panel, target taskpanel.Definition) (json.RawMessage, error) {

	var state map[string]any
	decoder := json.NewDecoder(bytes.NewReader(panel.State))
	decoder.UseNumber()
	if err := decoder.Decode(&state); err != nil {
		return nil, err
	}
	if err := taskpanel.ValidateState(panel.Definition, panel.State); err != nil {
		return nil, err
	}
	if panel.PluginVersion == easm.PanelVersion {
		delete(state, "relations")
		projectEarlierClues(state)
	}
	if target.Version == easm.LegacyPanelVersion {
		delete(state, "clouds")
		collection := state["collection"].(map[string]any)
		collection["steps"] = slices.DeleteFunc(collection["steps"].([]any), func(item any) bool {
			return item.(map[string]any)["id"] == string(easm.StepClouds)
		})
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	if err := taskpanel.ValidateState(target, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// The v1 and v2 enums cannot represent these clues. Only remove a link
// when its own feature or one of its referenced nodes is omitted.
func projectEarlierClues(state map[string]any) {
	removed := make(map[string]bool)
	nodes := slices.DeleteFunc(state["nodes"].([]any), func(item any) bool {
		node := item.(map[string]any)
		if v3Feature(node["featureKind"]) {
			removed[node["id"].(string)] = true
			return true
		}
		return false
	})
	state["nodes"] = nodes
	for _, item := range nodes {
		detail, _ := item.(map[string]any)["detail"].(map[string]any)
		delete(detail, "emails")
		if features, ok := detail["features"].([]any); ok {
			detail["features"] = slices.DeleteFunc(features, func(item any) bool {
				feature := item.(map[string]any)
				id, _ := feature["node_id"].(string)
				return v3Feature(feature["kind"]) || removed[id]
			})
		}
	}
	state["edges"] = slices.DeleteFunc(state["edges"].([]any), func(item any) bool {
		edge := item.(map[string]any)
		return removed[edge["source"].(string)] || removed[edge["target"].(string)]
	})
}

func v3Feature(kind any) bool {
	switch kind {
	case "vuln", "url", "person", "address", "other":
		return true
	default:
		return false
	}
}
