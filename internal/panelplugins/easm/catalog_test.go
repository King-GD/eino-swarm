package easm

import (
	"encoding/json"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

// The bundled state schema still accepts historical fields and step IDs.
func TestAStoredPanelFromThePreviousPipelineValidates(t *testing.T) {
	_, definition, err := PanelDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	stored := json.RawMessage(`{"schema_version":1,"title":"Subject","query":"org=\"Subject\"","collection":{"status":"done","steps":[{"id":"organizations","status":"done"},{"id":"summary","status":"done"},{"id":"heat","status":"failed","code":"tool_error"}]},"nodes":[{"id":"root","kind":"root","label":"Subject"},{"id":"domain:old.test","kind":"domain","label":"old.test","detail":{"basis":[{"source":"organizations"}]}}],"edges":[{"source":"root","target":"domain:old.test","confirmed":true}],"heat":[],"components":[]}`)
	if err := taskpanel.ValidateState(definition, stored); err != nil {
		t.Fatal(err)
	}
}
