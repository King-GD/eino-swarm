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

// The v1 and v2 enums cannot represent these clues. Keep the supported part
// of each rooted path even when its original source is omitted.
func projectEarlierClues(state map[string]any) {
	omitted := make(map[string]bool)
	var root string
	saved := state["nodes"].([]any)
	nodes := slices.DeleteFunc(saved, func(item any) bool {
		node := item.(map[string]any)
		id := node["id"].(string)
		omit := v3Feature(node["featureKind"])
		omitted[id] = omit
		if node["kind"] == "root" && !omit {
			root = id
		}
		return omit
	})
	state["nodes"] = nodes
	for _, item := range nodes {
		detail, _ := item.(map[string]any)["detail"].(map[string]any)
		delete(detail, "emails")
		if features, ok := detail["features"].([]any); ok {
			detail["features"] = slices.DeleteFunc(features, func(item any) bool {
				feature := item.(map[string]any)
				id, _ := feature["node_id"].(string)
				return v3Feature(feature["kind"]) || omitted[id]
			})
		}
	}
	if len(nodes) != len(saved) {
		state["edges"] = projectEarlierEdges(state["edges"].([]any), omitted, root)
	}
}

func projectEarlierEdges(edges []any, omitted map[string]bool, root string) []any {
	children := make(map[string][]int)
	for i, item := range edges {
		edge := item.(map[string]any)
		source := edge["source"].(string)
		children[source] = append(children[source], i)
	}
	// Walk only the original rooted graph. Historical detached edges cannot
	// establish a new path to the subject during a downgrade.
	bridges := make(map[int]string)
	if root != "" {
		nearest := map[string]string{root: root}
		for pending := []string{root}; len(pending) > 0; {
			source := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			for _, i := range children[source] {
				target := edges[i].(map[string]any)["target"].(string)
				omit, known := omitted[target]
				if !known || nearest[target] != "" {
					continue
				}
				nearest[target] = target
				if omit {
					nearest[target] = nearest[source]
				} else if omitted[source] {
					bridges[i] = nearest[source]
				}
				pending = append(pending, target)
			}
		}
	}
	projected := edges[:0]
	for i, item := range edges {
		edge := item.(map[string]any)
		if source := bridges[i]; source != "" {
			// A path through an omitted node is not direct confirmation.
			projected = append(projected, map[string]any{"source": source, "target": edge["target"]})
		} else if !omitted[edge["source"].(string)] && !omitted[edge["target"].(string)] {
			projected = append(projected, item)
		}
	}
	return projected
}

func v3Feature(kind any) bool {
	switch kind {
	case "vuln", "url", "person", "address", "other":
		return true
	default:
		return false
	}
}
