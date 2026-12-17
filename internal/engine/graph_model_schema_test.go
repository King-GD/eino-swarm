package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	jsonschema "github.com/eino-contrib/jsonschema"
)

func TestGraphWriteSchemaDescribesOnlyUsableArraysAndFields(t *testing.T) {
	info, err := (&Engine{}).graphTools(&store.Turn{}, false)[1].Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	spec, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	checkGraphWriteSchema(t, spec)
}

func checkGraphWriteSchema(t *testing.T, spec *jsonschema.Schema) {
	t.Helper()
	if spec == nil || spec.Properties == nil {
		t.Error("missing graph write fields")
		return
	}
	closed := func(name string, schema *jsonschema.Schema) {
		raw, _ := json.Marshal(schema.AdditionalProperties)
		if string(raw) != "false" {
			t.Errorf("%s accepts undeclared fields", name)
		}
	}
	closed("batch", spec)
	if spec.Properties.Len() != len(graphWriteCollections) {
		t.Error("expected only the four change collections")
	}
	for _, name := range graphWriteCollections {
		field := spec.Properties.Value(name)
		if field == nil || field.Type != "array" || field.Items == nil || field.Items.Type != "object" {
			t.Errorf("%s must be a native array of objects", name)
			continue
		}
		item := field.Items
		closed(name, item)
		cite := item.Properties.Value("citations").Items
		closed("citation", cite)
		if cite.Properties.Value("source_ref").Minimum != "1" || cite.Properties.Value("passage").MinLength == nil ||
			cite.Properties.Value("quote").MinLength == nil {
			t.Errorf("%s admits invalid evidence placeholders", name)
		}
		switch name {
		case "subjects":
			if len(item.AnyOf) != 2 || !slices.Equal(item.AnyOf[0].Required, []string{"kind", "attrs"}) ||
				!slices.Equal(item.AnyOf[1].Required, []string{"id"}) {
				t.Error("missing subject identity choices")
			}
			enum := item.Properties.Value("kind").Enum
			for _, kind := range graph.MustDefault().IDs() {
				if !slices.Contains(enum, any(kind)) {
					t.Errorf("missing catalog kind %q", kind)
				}
			}
		case "todos":
			if len(item.AnyOf) != 2 || !slices.Equal(item.AnyOf[0].Required, []string{"title"}) ||
				!slices.Equal(item.AnyOf[1].Required, []string{"id"}) {
				t.Error("missing to-do identity choices")
			}
		case "links", "link_edits":
			attrs := item.Properties.Value("attrs")
			if attrs.Properties == nil || attrs.Properties.Value("detail") == nil || attrs.Properties.Value("detail").Type != "string" {
				t.Errorf("%s does not describe attrs.detail", name)
			}
		}
	}
}
