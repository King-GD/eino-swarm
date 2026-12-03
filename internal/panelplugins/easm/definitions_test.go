package easm

import (
	"encoding/json"
	"testing"

	"github.com/LubyRuffy/eino-swarm/frontend"
	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

// Release v0.2.2 shipped these definitions. Comparing the whole pinned
// contract catches a later enum edit that would strand its saved panels.
func TestLegacyEASMDefinitionsMatchTheRelease(t *testing.T) {
	for _, tc := range []struct {
		raw    []byte
		digest string
	}{
		{frontend.EASMV1Definition(), "58751c4e954cd9b160c20aeb1cb558669cf7c1fb24d2e842d5d2086bc6a61bcb"},
		{frontend.EASMV2Definition(), "d0d980b4874bf2232d54d89fd56ad728a1d6147b147b398dba409be2911d50bb"},
	} {
		got, err := taskpanel.Digest(json.RawMessage(tc.raw))
		if err != nil || got != tc.digest {
			t.Fatalf("published definition digest = %s, err = %v", got, err)
		}
	}
}

func TestPublishedEASMDefinitionsPreserveEarlierStates(t *testing.T) {
	published, err := PanelVersions()
	if err != nil {
		t.Fatal(err)
	}
	if len(published) != 3 {
		t.Fatalf("published contracts = %d", len(published))
	}
	for i, want := range []string{"1", "2", "3"} {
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
	// The same v3 contract introduces both mailboxes and cross-branch relations.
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
	if err := taskpanel.ValidateState(published[1], withRelations); err == nil {
		t.Fatal("v2 accepted relations introduced in v3")
	}
	if err := taskpanel.ValidateState(current, withRelations); err != nil {
		t.Fatal(err)
	}
	// The type is an enumeration: free text is refused at the schema.
	portrait["relations"] = []any{map[string]any{"source": "b", "target": "a", "type": "anything", "confirmed": true}}
	freeText, _ := json.Marshal(portrait)
	if err := taskpanel.ValidateState(current, freeText); err == nil {
		t.Fatal("v3 accepted a relation type outside the enumeration")
	}
}

func TestEASMDefinitionsRefuseMissingOrInvalidEmbeddedContracts(t *testing.T) {
	validLegacy := frontend.EASMV1Definition()
	validCatalog := frontend.TaskPanelCatalog()
	validPrevious := frontend.EASMV2Definition()
	wrong := []byte(`{"id":"easm-asset-portrait","version":"99"}`)
	for _, input := range []struct{ legacy, previous, catalog []byte }{
		{nil, validPrevious, validCatalog},
		{validLegacy, nil, validCatalog},
		{validLegacy, wrong, validCatalog},
		{wrong, validPrevious, validCatalog},
		{validLegacy, validPrevious, nil},
		{validLegacy, validPrevious, []byte("[]")},
	} {
		if _, err := decodePanelDefinitions(input.legacy, input.previous, input.catalog); err == nil {
			t.Fatal("invalid catalog data was accepted")
		}
	}
}

// The manifest and the transfer both name the same contract: an unnamed phone
// gets the oldest still-readable one, never the current schema.
func TestClientVersionNamesTheContractAPhoneReceives(t *testing.T) {
	for _, tc := range []struct{ stored, requested, want string }{
		{"3", "", "1"},
		{"3", "1", "1"},
		{"3", "2", "2"},
		{"3", "3", "3"},
		{"2", "3", "2"},
		{"2", "", "1"},
		{"3", "9", ""},
		{"4", "3", ""},
		{"custom", "3", ""},
	} {
		if got := ClientVersion(tc.stored, tc.requested); got != tc.want {
			t.Fatalf("ClientVersion(%q, %q) = %q, want %q", tc.stored, tc.requested, got, tc.want)
		}
	}
}
