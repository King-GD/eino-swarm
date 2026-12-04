package engine

import (
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/eino-contrib/jsonschema"
	orderedmap "github.com/wk8/go-ordered-map/v2"
)

const (
	graphSemanticEndpointDefinition = "graphEndpoint"
	graphSemanticSubjectDefinition  = "graphNewSubject"
	graphSemanticCitationDefinition = "graphCitations"
)

// Derive the request schema from the same public kind catalog as the graph
// writer. Share it across both roles and replacements in a generation.
var graphSemanticCatalogDefinitions = sync.OnceValue(func() jsonschema.Definitions {
	catalog := graph.MustDefault()
	endpoints, subjects := &jsonschema.Schema{}, &jsonschema.Schema{}
	definitions := jsonschema.Definitions{
		graphSemanticEndpointDefinition: endpoints,
		graphSemanticSubjectDefinition:  subjects,
	}
	for _, kind := range catalog.Kinds {
		attributes := orderedmap.New[string, *jsonschema.Schema]()
		for _, field := range kind.Attrs {
			if field.Secret {
				continue
			}
			property := &jsonschema.Schema{Type: "string"}
			switch field.Type {
			case graph.TypeInt:
				property.Type = "integer"
			case graph.TypeList:
				property.Type = "array"
				property.Items = &jsonschema.Schema{Type: "string"}
			}
			if field.Name == "name" {
				switch kind.ID {
				case "other", "table":
					property.Pattern = `^[^\s:：=＝()（）]+$`
				case "account":
					property.Pattern = `^[^\s@:：=＝()（）]+$`
				}
			}
			attributes.Set(field.Name, property)
		}
		attrs := &jsonschema.Schema{Type: "object", Properties: attributes, AdditionalProperties: jsonschema.FalseSchema}
		for _, key := range kind.Keys {
			required := key.Required
			if len(required) == 0 {
				required = key.Parts
			}
			if len(kind.Keys) == 1 {
				attrs.Required = required
			} else {
				attrs.AnyOf = append(attrs.AnyOf, &jsonschema.Schema{Required: required})
			}
		}
		attributeDefinition := "attrs_" + kind.ID
		definitions[attributeDefinition] = attrs
		kindSchema := &jsonschema.Schema{Type: "string", Enum: []any{kind.ID}}
		endpoint := orderedmap.New[string, *jsonschema.Schema]()
		endpoint.Set("kind", kindSchema)
		endpoint.Set("attrs", graphSemanticSchemaReference(attributeDefinition))
		endpoints.AnyOf = append(endpoints.AnyOf, &jsonschema.Schema{
			Type: "object", Properties: endpoint, AdditionalProperties: jsonschema.FalseSchema,
			Required: []string{"kind", "attrs"},
		})
		subject := orderedmap.New[string, *jsonschema.Schema]()
		subject.Set("kind", kindSchema)
		subject.Set("attrs", graphSemanticSchemaReference(attributeDefinition))
		subject.Set("citations", graphSemanticSchemaReference(graphSemanticCitationDefinition))
		subject.Set("status", &jsonschema.Schema{Type: "string", Enum: []any{graph.StatusLead}})
		subjects.AnyOf = append(subjects.AnyOf, &jsonschema.Schema{
			Type: "object", Properties: subject, AdditionalProperties: jsonschema.FalseSchema,
			Required: []string{"kind", "attrs", "citations"},
		})
	}
	return definitions
})

func graphSemanticSchemaReference(name string) *jsonschema.Schema {
	return &jsonschema.Schema{Ref: "#/$defs/" + name}
}
