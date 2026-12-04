package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

type graphSemanticDrafts struct {
	Proposals []graphSemanticProposal `json:"proposals"`
}

type graphSemanticDecisions struct {
	Reviews []graphReviewDecision `json:"reviews"`
}

func graphSemanticDraftSchema(sources []graphSemanticSource) *jsonschema.Schema {
	reflector := jsonschema.Reflector{DoNotReference: true}
	doc := reflector.Reflect(graphSemanticDrafts{})
	doc.Version = ""
	doc.ID = ""
	doc.Definitions = maps.Clone(graphSemanticCatalogDefinitions())
	proposals, _ := doc.Properties.Get("proposals")
	limit := uint64(len(sources))
	proposals.MaxItems = &limit
	draft := proposals.Items
	round, _ := draft.Properties.Get("source")
	for _, source := range sources {
		round.Enum = append(round.Enum, source.Seq)
	}
	if len(sources) == 1 {
		draft.Required = nil // The host supplies the single round's source.
	}
	facts, _ := draft.Properties.Get("facts")
	citations, _ := facts.Items.Properties.Get("citations")
	minCitations := uint64(1)
	citations.MinItems = &minCitations
	citations.Items.Required = []string{"source_ref"}
	citationRef, _ := citations.Items.Properties.Get("source_ref")
	for _, ref := range graphSemanticOfferedCitationRefs(sources) {
		citationRef.Enum = append(citationRef.Enum, ref)
	}
	citations.Items.AnyOf = []*jsonschema.Schema{
		{Required: []string{"quote"}},
		{Required: []string{"passage"}},
	}
	for _, locator := range []string{"quote", "passage"} {
		field, _ := citations.Items.Properties.Get(locator)
		field.MinLength = &minCitations
	}
	doc.Definitions[graphSemanticCitationDefinition] = citations
	limitNewGraphFactSchema(facts.Items)
	edits, _ := draft.Properties.Get("link_edits")
	edits.Items.Properties.Set("citations", graphSemanticSchemaReference(graphSemanticCitationDefinition))
	replacement, _ := edits.Items.Properties.Get("replacement")
	limitNewGraphFactSchema(replacement)
	todos, _ := draft.Properties.Get("todos")
	todos.Items.Properties.Set("citations", graphSemanticSchemaReference(graphSemanticCitationDefinition))
	subjects, _ := draft.Properties.Get("subjects")
	existingSubject := subjects.Items
	existingSubject.Properties.Delete("ref")
	existingSubject.Properties.Delete("kind")
	existingSubject.Properties.Set("citations", graphSemanticSchemaReference(graphSemanticCitationDefinition))
	existingSubject.Required = []string{"id", "version", "citations"}
	subjects.Items = &jsonschema.Schema{AnyOf: []*jsonschema.Schema{
		graphSemanticSchemaReference(graphSemanticSubjectDefinition), existingSubject,
	}}
	if len(sources) == 1 && sources[0].Repair != nil {
		limitGraphSemanticRepair(doc, draft, sources[0].Repair)
	}
	return doc
}

// Native draft formats constrain reference numbers to the evidence in this
// request. A particular proposal's current and earlier scopes are still
// checked separately against its original events.
func graphSemanticOfferedCitationRefs(sources []graphSemanticSource) []int64 {
	seen := make(map[int64]struct{})
	for _, source := range graphSemanticWireSources(sources) {
		if source.Seq != 0 && source.Text != "" {
			seen[source.Seq] = struct{}{}
		}
		for _, passages := range [][]graphSemanticPassage{source.Evidence, source.Prior} {
			for _, passage := range passages {
				if passage.Seq != 0 && passage.Text != "" {
					seen[passage.Seq] = struct{}{}
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func limitGraphSemanticRepair(doc, draft *jsonschema.Schema, repair *graphReviewRepairRequest) {
	if repair.Subject != nil {
		for _, section := range []string{"facts", "link_edits", "todos"} {
			draft.Properties.Delete(section)
		}
		delete(doc.Definitions, graphSemanticEndpointDefinition)
		subjects, _ := draft.Properties.Get("subjects")
		one := uint64(1)
		draft.Required = []string{"subjects"}
		subjects.MinItems, subjects.MaxItems = &one, &one
		subjects.Items = graphSemanticSchemaReference(graphSemanticSubjectDefinition)
		return
	}
	delete(doc.Definitions, graphSemanticSubjectDefinition)
	draft.Properties.Delete("subjects")
	draft.Properties.Delete("todos")
	allowLegacyEdit := repair.Section == "facts" && repair.Fact != nil &&
		(repair.Fact.ID != "" || repair.Fact.Target != nil)
	for _, section := range []string{"facts", "link_edits"} {
		if section == repair.Section || (section == "link_edits" && allowLegacyEdit) {
			items, _ := draft.Properties.Get(section)
			one := uint64(1)
			items.MaxItems = &one
		} else {
			draft.Properties.Delete(section)
		}
	}
}

func limitNewGraphFactSchema(fact *jsonschema.Schema) {
	for _, name := range []string{"id", "version", "target", "status"} {
		fact.Properties.Delete(name)
	}
	fact.Required = []string{"from", "rel", "to", "citations"}
	fact.Properties.Set("citations", graphSemanticSchemaReference(graphSemanticCitationDefinition))
	for _, role := range []string{"from", "to"} {
		fact.Properties.Set(role, graphSemanticSchemaReference(graphSemanticEndpointDefinition))
	}
	relation, _ := fact.Properties.Get("rel")
	minimum, maximum := uint64(1), uint64(graph.MaxRel)
	relation.MinLength, relation.MaxLength = &minimum, &maximum
}

func graphSemanticReviewSchema(candidates []graphReviewCandidate) *jsonschema.Schema {
	reflector := jsonschema.Reflector{DoNotReference: true}
	doc := reflector.Reflect(graphSemanticDecisions{})
	doc.Version = ""
	doc.ID = ""
	reviews, _ := doc.Properties.Get("reviews")
	count := uint64(len(candidates))
	reviews.MinItems, reviews.MaxItems = &count, &count
	id, _ := reviews.Items.Properties.Get("id")
	for _, candidate := range candidates {
		id.Enum = append(id.Enum, candidate.ID)
	}
	verdict, _ := reviews.Items.Properties.Get("verdict")
	verdict.Enum = []any{"supported", "unsupported"}
	var offers []any
	for _, candidate := range candidates {
		for _, offer := range candidate.PrimaryProof {
			offers = append(offers, offer.ID)
		}
	}
	if len(offers) == 0 {
		reviews.Items.Properties.Delete("proof")
	} else {
		one, max := uint64(1), uint64(graphReviewPrimaryUsed)
		reviews.Items.Properties.Set("proof", &jsonschema.Schema{Type: "array", MinItems: &one, MaxItems: &max,
			Items: &jsonschema.Schema{Type: "integer", Enum: offers}})
	}
	return doc
}

type graphSemanticFormatKey struct{}

type graphSemanticFormat struct {
	unsupported bool
}

func generateGraphSemanticJSON(ctx context.Context, chat model.BaseChatModel, name string, spec *jsonschema.Schema,
	input []*schema.Message, opts ...model.Option,
) (*schema.Message, error) {
	ctx = provider.WithSingleGenerateDeadline(ctx)
	format, _ := ctx.Value(graphSemanticFormatKey{}).(*graphSemanticFormat)
	if format == nil || !format.unsupported {
		result, err := chat.Generate(provider.WithResponseJSONSchema(ctx, name, spec), input, opts...)
		if ctx.Err() != nil || !provider.ResponseJSONSchemaUnsupported(err) {
			return result, err
		}
		if format != nil {
			format.unsupported = true
		}
	}
	return chat.Generate(provider.WithoutResponseJSONSchema(ctx), input, opts...)
}
