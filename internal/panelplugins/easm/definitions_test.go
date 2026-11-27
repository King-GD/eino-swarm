package easm

import (
	"encoding/json"
	"testing"

	"github.com/LubyRuffy/eino-swarm/frontend"
	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

func TestPublishedEASMDefinitionsPreserveEarlierStates(t *testing.T) {
	published, err := PanelVersions()
	if err != nil {
		t.Fatal(err)
	}
	if len(published) != 4 {
		t.Fatalf("published contracts = %d", len(published))
	}
	for i, want := range []string{"1", "2", "3", "4"} {
		if published[i].ID != PanelID || published[i].Version != want {
			t.Fatalf("definition %d identity = %s v%s", i, published[i].ID, published[i].Version)
		}
		if err := taskpanel.ValidateDefinition(published[i]); err != nil {
			t.Fatal(err)
		}
	}
	legacy, current := published[0], published[len(published)-1]
	// Each contract must validate the bytes it inherits at upgrade and still
	// distinguish the older phone's more restrictive state shape.
	if err := taskpanel.ValidateState(current, legacy.InitialState); err != nil {
		t.Fatal(err)
	}
	if err := taskpanel.ValidateState(legacy, current.InitialState); err == nil {
		t.Fatal("v1 accepted the current initial state")
	}
	var portrait map[string]any
	if err = json.Unmarshal(current.InitialState, &portrait); err != nil {
		t.Fatal(err)
	}
	portrait["nodes"] = []any{map[string]any{"id": "root", "kind": "root", "label": "Subject",
		"detail": map[string]any{"emails": []any{map[string]any{"address": "contact@example.test"}}}}}
	withEmails, err := json.Marshal(portrait)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskpanel.ValidateState(published[1], withEmails); err == nil {
		t.Fatal("v2 accepted a mailbox introduced in v3")
	}
	if err := taskpanel.ValidateState(current, withEmails); err != nil {
		t.Fatal(err)
	}
	// v4 adds cross-branch relations beside the tree; v3 must still refuse them
	// so a v3 phone is never handed a field its renderer does not know.
	portrait["nodes"] = []any{
		map[string]any{"id": "root", "kind": "root", "label": "Subject"},
		map[string]any{"id": "a", "kind": "domain", "label": "a.test"},
		map[string]any{"id": "b", "kind": "feature", "featureKind": "icp", "label": "filing"},
	}
	portrait["edges"] = []any{map[string]any{"source": "root", "target": "a"}, map[string]any{"source": "root", "target": "b"}}
	portrait["relations"] = []any{map[string]any{"source": "b", "target": "a", "type": "icp_covers", "confirmed": true}}
	withRelations, err := json.Marshal(portrait)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskpanel.ValidateState(published[2], withRelations); err == nil {
		t.Fatal("v3 accepted relations introduced in v4")
	}
	if err := taskpanel.ValidateState(current, withRelations); err != nil {
		t.Fatal(err)
	}
	// The type is an enumeration: free text is refused at the schema.
	portrait["relations"] = []any{map[string]any{"source": "b", "target": "a", "type": "anything", "confirmed": true}}
	freeText, _ := json.Marshal(portrait)
	if err := taskpanel.ValidateState(current, freeText); err == nil {
		t.Fatal("v4 accepted a relation type outside the enumeration")
	}
}

func TestEASMDefinitionsRefuseMissingOrInvalidEmbeddedContracts(t *testing.T) {
	validLegacy := frontend.EASMV1Definition()
	validCatalog := frontend.TaskPanelCatalog()
	validPrevious := frontend.EASMV2Definition()
	validMailbox := frontend.EASMV3Definition()
	wrong := []byte(`{"id":"easm-asset-portrait","version":"99"}`)
	for _, input := range []struct{ legacy, previous, mailbox, catalog []byte }{
		{nil, validPrevious, validMailbox, validCatalog},
		{validLegacy, nil, validMailbox, validCatalog},
		{validLegacy, validPrevious, nil, validCatalog},
		{validLegacy, wrong, validMailbox, validCatalog},
		{validLegacy, validPrevious, wrong, validCatalog},
		{wrong, validPrevious, validMailbox, validCatalog},
		{validLegacy, validPrevious, validMailbox, nil},
		{validLegacy, validPrevious, validMailbox, []byte("[]")},
	} {
		if _, err := decodePanelDefinitions(input.legacy, input.previous, input.mailbox, input.catalog); err == nil {
			t.Fatal("invalid catalog data was accepted")
		}
	}
}

// The manifest and the transfer both name the same contract: an unnamed phone
// gets the oldest still-readable one, never the current schema.
func TestClientVersionNamesTheContractAPhoneReceives(t *testing.T) {
	for _, tc := range []struct{ stored, requested, want string }{
		{"4", "", "1"},
		{"4", "3", "3"},
		{"4", "4", "4"},
		{"3", "4", "3"},
		{"3", "", "1"},
		{"3", "1", "1"},
		{"3", "2", "2"},
		{"3", "3", "3"},
		{"2", "3", "2"},
		{"2", "", "1"},
		{"3", "9", "3"},
		{"custom", "3", ""},
	} {
		if got := ClientVersion(tc.stored, tc.requested); got != tc.want {
			t.Fatalf("ClientVersion(%q, %q) = %q, want %q", tc.stored, tc.requested, got, tc.want)
		}
	}
}
