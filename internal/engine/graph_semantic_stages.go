package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

const graphStageMaxItems = 32

const graphStageSubjectPrompt = `Extract the explicitly named subjects relevant to the recorded work. Return only {"subjects":[{"kind":"...","attrs":{...},"quote":"..."}]}.
Include each distinct subject once, with a catalog identity taken literally from the text and one unique verbatim excerpt containing that identity. Use only the required identity attribute(s). When an explicit alias names the same thing, keep its full identifying name once. Preserve names in their original language and spelling. Keep a named actor or recipient of an explicit work action even when named only once. Include explicitly recorded standalone entries, including catalog or inventory entries that have no relation. Keep a full URL and a separately identified host or domain as distinct subjects when the text explicitly states both. For a repository owner/name with no observed host, use its path. Ignore only people or items incidental to the recorded work. Do not invent subjects or a parent directory from a file path. An empty result is {"subjects":[]}.
Kinds and their identity attribute(s): `

const graphStageLinkPrompt = `Find the direct, affirmative relationships explicitly stated in the original text between the supplied subjects. Return only {"links":[{"from":"s1","rel":"short relation","to":"s2","quote":"exact original excerpt"}]}.
Use only supplied subject handles. The phrase must read from the acting subject to the receiving subject. Keep one edge for each distinct affirmative clause. Cite the complete, unique verbatim excerpt that states the relationship and independently names both subjects. The supplied aliases and aliases explicitly introduced in the text can name the same subject. Do not connect subjects solely because they share a text. Leave out negated, hypothetical, or speculative relationships. If no relationship is stated, return {"links":[]}. `

const graphStageSubjectSchema = `{"type":"object","required":["subjects"],"additionalProperties":false,"properties":{"subjects":{"type":"array","items":{"type":"object","required":["kind","attrs","quote"],"additionalProperties":false,"properties":{"kind":{"type":"string"},"attrs":{"type":"object","additionalProperties":{"type":"string"}},"quote":{"type":"string"}}}}}}`
const graphStageLinkSchema = `{"type":"object","required":["links"],"additionalProperties":false,"properties":{"links":{"type":"array","items":{"type":"object","required":["from","to","rel","quote"],"additionalProperties":false,"properties":{"from":{"type":"string"},"to":{"type":"string"},"rel":{"type":"string"},"quote":{"type":"string"}}}}}}`

type graphStageSubject struct {
	Kind  string         `json:"kind"`
	Attrs map[string]any `json:"attrs"`
	Quote string         `json:"quote"`
}

type graphStageLink struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Rel   string `json:"rel"`
	Quote string `json:"quote"`
}

type graphStageOption struct {
	Handle  string   `json:"handle"`
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
}

type graphStageEndpoint struct {
	id    string
	names []string
}

type graphStageLinkInput struct {
	Text     string             `json:"text"`
	Subjects []graphStageOption `json:"subjects"`
}

func (rt *runtime) enrichGraphBasic(ctx context.Context, turn *store.Turn) (string, error) {
	e := rt.engine
	ctx = context.WithValue(ctx, graphSemanticFormatKey{}, &graphSemanticFormat{})
	const pageSize = 32
	var cursor int64
	var chat model.BaseChatModel
	var incomplete error
	written, reviewed := 0, 0
	for {
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		rounds, err := e.store.GraphSemanticBasicRounds(ctx, turn, swarm.DefaultManagerID, cursor, pageSize, graphSemanticExcerpt)
		if err != nil {
			return "", err
		}
		for _, round := range rounds {
			if err := context.Cause(ctx); err != nil {
				return "", err
			}
			if !e.graphEnabled(turn) {
				return "", ErrGraphDisabled
			}
			if chat == nil {
				chat, err = e.graphEnrichmentModel(ctx, turn)
				if err != nil {
					return "", err
				}
			}
			changed, err := e.enrichBasicRound(ctx, turn, chat, round)
			reviewed++
			if changed {
				written++
			}
			var partial *graphEnrichmentIncomplete
			if err != nil && !errors.As(err, &partial) {
				return "", err
			}
			incomplete = errors.Join(incomplete, err)
		}
		if len(rounds) < pageSize {
			break
		}
		cursor = rounds[len(rounds)-1].TurnSeq
	}
	if reviewed == 0 {
		return "No completed answer excerpts need subject and relationship enrichment.", nil
	}
	return fmt.Sprintf("Recorded subjects and relationships from %d of %d answer excerpts.", written, reviewed), incomplete
}

func (e *Engine) enrichBasicRound(ctx context.Context, turn *store.Turn, chat model.BaseChatModel, round store.GraphSemanticRound) (bool, error) {
	source := store.GraphCitationSource{ThreadID: turn.ThreadID, TurnID: round.TurnID, Seq: round.Seq, Text: round.Text}
	caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID}
	subjects, found, err := e.store.GraphSemanticStageResult(ctx, turn.ThreadID, round.ID, store.GraphSemanticSubjects)
	if err != nil {
		return false, err
	}
	aliases, err := e.graphStagePriorAliases(ctx, turn.ThreadID, round)
	if err != nil {
		return false, err
	}
	changed, subjectsComplete := false, true
	var partial error
	if !found {
		var drafts struct {
			Subjects []graphStageSubject `json:"subjects"`
		}
		err := e.generateGraphStage(ctx, turn, chat, "staged_subjects", "subjects", graphStageSubjectPrompt+graph.MustDefault().DescribeIdentities(), source.Text, graphStageSubjectSchema, &drafts)
		if err != nil {
			return false, graphStageFailure(ctx, source.Seq, err)
		}
		if drafts.Subjects == nil || len(drafts.Subjects) > graphStageMaxItems {
			return false, graphStageFailure(ctx, source.Seq, fmt.Errorf("%w: missing or unbounded subjects", graph.ErrInvalid))
		}
		batches, invalid := graphStageSubjects(source, drafts.Subjects)
		if err := e.reuseGraphStageAliasSubjects(ctx, turn.ThreadID, aliases, batches); err != nil {
			return false, err
		}
		var refused int
		subjects, refused, changed, err = e.applyGraphStage(ctx, caller, round.ID, source, store.GraphSemanticSubjects, batches, invalid == 0)
		if err != nil {
			return false, graphStageFailure(ctx, source.Seq, err)
		}
		if invalid += refused; invalid > 0 {
			subjectsComplete = false
			partial = graphStageFailure(ctx, source.Seq, fmt.Errorf("%w: refused %d subject proposals", graph.ErrInvalid, invalid))
		}
	}
	options, known := graphStageOptions(source.Text, subjects.Subjects, aliases)
	var batches []graph.Batch
	invalid := 0
	if len(options) >= 2 {
		wire, err := json.Marshal(graphStageLinkInput{Text: source.Text, Subjects: options})
		if err != nil {
			return changed, err
		}
		var drafts struct {
			Links []graphStageLink `json:"links"`
		}
		if err := e.generateGraphStage(ctx, turn, chat, "staged_links", "links", graphStageLinkPrompt, string(wire), graphStageLinkSchema, &drafts); err != nil {
			return changed, graphStageFailure(ctx, source.Seq, errors.Join(partial, err))
		}
		if drafts.Links == nil || len(drafts.Links) > graphStageMaxItems {
			return changed, graphStageFailure(ctx, source.Seq, errors.Join(partial, fmt.Errorf("%w: missing or unbounded relationships", graph.ErrInvalid)))
		}
		batches, invalid = graphStageLinks(source, known, drafts.Links)
	}
	_, refused, linked, err := e.applyGraphStage(ctx, caller, round.ID, source, store.GraphSemanticRelationships, batches, subjectsComplete && invalid == 0)
	if err != nil {
		return changed, graphStageFailure(ctx, source.Seq, err)
	}
	if invalid += refused; invalid > 0 {
		partial = errors.Join(partial, graphStageFailure(ctx, source.Seq, fmt.Errorf("%w: refused %d relationship proposals", graph.ErrInvalid, invalid)))
	}
	return changed || linked, partial
}

// Keep alias declarations within the same recent-evidence window as detailed
// enrichment. An earlier committed subject receipt supplies the stable ID.
func (e *Engine) graphStagePriorAliases(ctx context.Context, owner string, round store.GraphSemanticRound) (map[string]graph.SubjectResult, error) {
	prior, err := e.store.GraphSemanticRecent(ctx, owner, swarm.DefaultManagerID, round.TurnSeq, graphSemanticPrimaryExcerpt)
	if err != nil {
		return nil, err
	}
	current := strings.ToLower(round.Text)
	introduced := map[string]bool{}
	for offset, char := range current {
		if char == '(' || char == '（' {
			if alias := graphStageAliasAt(current[offset:]); alias != "" {
				introduced[alias] = true
			}
		}
	}
	aliases := map[string]graph.SubjectResult{}
	for _, event := range prior {
		if event.Failed || !strings.ContainsAny(event.Text, "（(") {
			continue
		}
		stage, _, err := e.store.GraphSemanticStageResult(ctx, owner, event.ID, store.GraphSemanticSubjects)
		if err != nil {
			return nil, err
		}
		for _, subject := range stage.Subjects {
			if subject.ID == "" || subject.Name == "" {
				continue
			}
			for _, alias := range graphStageNames(event.Text, subject.Name)[1:] {
				if introduced[alias] || len(graphStageNameSpans(current, alias)) == 0 {
					continue
				}
				if previous, seen := aliases[alias]; seen && previous.ID != subject.ID {
					aliases[alias] = graph.SubjectResult{}
				} else {
					aliases[alias] = subject
				}
			}
		}
	}
	return aliases, nil
}

// Cite the new literal mention on the original subject. This gives the
// relationship stage a current subject receipt without rewriting its identity.
func (e *Engine) reuseGraphStageAliasSubjects(ctx context.Context, owner string, aliases map[string]graph.SubjectResult, batches []graph.Batch) error {
	if len(aliases) == 0 {
		return nil
	}
	catalog := graph.MustDefault()
	for _, batch := range batches {
		in := &batch.Subjects[0]
		kind := catalog.Kind(in.Kind)
		label := strings.ToLower(kind.DisplayName(in.Attrs))
		prior := aliases[label]
		if prior.ID == "" || prior.Kind != kind.ID || len(graphStageNameSpans(strings.ToLower(in.Citations[0].Quote), label)) == 0 {
			continue
		}
		// Only replace an alias spelling by itself. The normal writer must
		// see any additional identifiers, even if their keys are new.
		if len(in.Attrs) != 1 || len(kind.Display) == 0 || in.Attrs[kind.Display[0]] == nil {
			continue
		}
		keys, err := kind.IdentityKeys(in.Attrs)
		if err != nil || len(keys) != 1 {
			continue
		}
		key := keys[0]
		if slices.ContainsFunc(kind.Keys, func(fallback graph.KeyDef) bool {
			return slices.Contains(fallback.OnlyWithout, key.Name)
		}) {
			continue
		}
		id, err := e.store.GraphSubjectID(ctx, owner, kind.ID, key.Name, key.Value)
		var ambiguous *graph.AmbiguousError
		if errors.As(err, &ambiguous) {
			continue // Let the normal writer refuse just this item.
		}
		if err != nil {
			return err
		}
		if id == "" || id == prior.ID {
			*in = graph.SubjectInput{ID: prior.ID, Citations: in.Citations}
		}
	}
	return nil
}

func graphStageFailure(ctx context.Context, seq int64, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if errors.Is(err, ErrGraphDisabled) || errors.Is(err, store.ErrNotFound) {
		return err
	}
	return &graphEnrichmentIncomplete{seq: seq, cause: err}
}

func (e *Engine) generateGraphStage(ctx context.Context, turn *store.Turn, chat model.BaseChatModel,
	name, field, prompt, body, shape string, target any,
) error {
	var spec jsonschema.Schema
	if err := json.Unmarshal([]byte(shape), &spec); err != nil {
		return err
	}
	request, cancel := context.WithTimeout(ctx, graphSemanticDeadline)
	defer cancel()
	chat = e.graphSemanticPhase(turn, chat, field)
	result, err := generateGraphSemanticJSON(request, chat, name, &spec, []*schema.Message{
		schema.SystemMessage(prompt), schema.UserMessage(body),
	}, model.WithTools(nil), model.WithToolChoice(schema.ToolChoiceForbidden), model.WithMaxTokens(graphSemanticTokens))
	if err != nil {
		return err
	}
	if result == nil || len(result.ToolCalls) != 0 {
		return fmt.Errorf("%w: enrichment requires JSON text", graph.ErrInvalid)
	}
	if result.ResponseMeta != nil && (result.ResponseMeta.FinishReason == "length" || result.ResponseMeta.FinishReason == "max_tokens") {
		return swarm.ErrOutputBudget
	}
	if err := decodeGraphJSON(result.Content, field, target); err != nil {
		e.recordGraphParseFailure(turn, field, err)
		return fmt.Errorf("%w: %w", errGraphEnrichmentMalformedJSON, err)
	}
	return nil
}

func (e *Engine) applyGraphStage(ctx context.Context, caller store.GraphCaller, sourceID uint, source store.GraphCitationSource,
	stage store.GraphSemanticStage, batches []graph.Batch, complete bool,
) (graph.Result, int, bool, error) {
	unlock, err := e.lockGraphWrite(ctx, caller.TurnID)
	if err != nil {
		return graph.Result{}, 0, false, err
	}
	defer unlock()
	return e.store.ApplyGraphSemanticStage(ctx, caller, sourceID, source, stage, batches, complete)
}

func graphStageSubjects(source store.GraphCitationSource, drafts []graphStageSubject) ([]graph.Batch, int) {
	var subjects []graph.SubjectInput
	var named []string
	invalid := 0
	cat := graph.MustDefault()
	for _, draft := range drafts {
		kind := cat.Kind(draft.Kind)
		if kind == nil || !graphStageQuote(source.Text, draft.Quote) {
			invalid++
			continue
		}
		public, _ := cat.PublicAttrs(kind.ID, draft.Attrs)
		if len(public) != len(draft.Attrs) {
			invalid++
			continue
		}
		public = graphStageRepoPath(kind.ID, public)
		name := kind.DisplayName(public)
		if name == "" || !strings.Contains(strings.ToLower(draft.Quote), strings.ToLower(name)) {
			invalid++
			continue
		}
		subject := graph.SubjectInput{
			Kind: kind.ID, Attrs: public, Citations: []graph.Citation{{SourceRef: source.Seq, Quote: draft.Quote}},
		}
		classified := graph.ClassifyRepositorySubject(subject)
		classifiedKind := cat.Kind(classified.Kind)
		clean, err := classifiedKind.Clean(classified.Attrs)
		if err == nil {
			_, err = classifiedKind.IdentityKeys(clean)
		}
		if err != nil {
			invalid++
			continue
		}
		// Preserve the pre-classification body of previously accepted items.
		// The shared writer classifies only after looking up the item receipt.
		if attrs, err := kind.Clean(public); err == nil {
			subject.Attrs = attrs
		}
		subjects = append(subjects, subject)
		named = append(named, name)
	}
	aliases := graphStageDeclaredAliases(source.Text, named)
	batches := make([]graph.Batch, 0, len(subjects))
	for i, subject := range subjects {
		if canonical := aliases[strings.ToLower(named[i])]; canonical != "" && canonical != strings.ToLower(named[i]) {
			continue
		}
		batches = append(batches, graph.Batch{StrictEvidence: true, Subjects: []graph.SubjectInput{subject}})
	}
	return batches, invalid
}

// Collapse an expressly declared alias only when the canonical subject is
// also present in this response. An alias shared by multiple entries is
// ambiguous and keeps its own judgment, as does any alias-only response.
func graphStageDeclaredAliases(source string, identities []string) map[string]string {
	aliases := make(map[string]string)
	for _, identity := range identities {
		names := graphStageNames(source, identity)
		for _, alias := range names[1:] {
			if previous, seen := aliases[alias]; seen && previous != names[0] {
				aliases[alias] = ""
			} else {
				aliases[alias] = names[0]
			}
		}
	}
	return aliases
}

// Correct a hostless repository identity placed in the address field only
// when it is already a path. Never add a host or accept a malformed address.
func graphStageRepoPath(kind string, attrs map[string]any) map[string]any {
	if kind != "repo" || attrs["path"] != nil {
		return attrs
	}
	value, ok := attrs["url"].(string)
	if !ok {
		return attrs
	}
	value = strings.TrimSpace(value)
	if _, err := graph.NormalizeRepo(value); err == nil {
		return attrs
	}
	parts := strings.Split(value, "/")
	if len(parts) < 2 || strings.ContainsAny(value, ":@\\?#") {
		return attrs
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.IndexFunc(part, unicode.IsSpace) >= 0 {
			return attrs
		}
	}
	attrs = maps.Clone(attrs)
	delete(attrs, "url")
	attrs["path"] = value
	return attrs
}

func graphStageQuote(text, quote string) bool {
	if strings.TrimSpace(quote) == "" || len(quote) > graph.MaxCitationQuote || !utf8.ValidString(quote) {
		return false
	}
	index := strings.Index(text, quote)
	return index >= 0 && !strings.Contains(text[index+1:], quote)
}

func graphStageOptions(source string, subjects []graph.SubjectResult, aliases map[string]graph.SubjectResult) ([]graphStageOption, map[string]graphStageEndpoint) {
	ordered := append([]graph.SubjectResult(nil), subjects...)
	sort.Slice(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		return left.ID < right.ID
	})
	options := make([]graphStageOption, 0, len(ordered))
	known := make(map[string]graphStageEndpoint, len(ordered))
	seen := make(map[string]bool, len(ordered))
	declared := make(map[string]string)
	committed := make(map[string]bool, len(ordered))
	for _, subject := range ordered {
		if subject.ID == "" {
			continue
		}
		committed[subject.ID] = true
		name := strings.ToLower(subject.Name)
		if previous, found := declared[name]; found && previous != subject.ID {
			declared[name] = ""
		} else {
			declared[name] = subject.ID
		}
	}
	historical := make(map[string][]string)
	spellings := slices.Collect(maps.Keys(declared))
	for alias, prior := range aliases {
		if current, found := declared[alias]; committed[prior.ID] && (!found || current == prior.ID) {
			historical[prior.ID] = append(historical[prior.ID], alias)
			spellings = append(spellings, alias)
		}
	}
	declarations := graphStageDeclaredAliases(source, spellings)
	for _, subject := range ordered {
		if subject.ID == "" || seen[subject.ID] {
			continue
		}
		handle := fmt.Sprintf("s%d", len(options)+1)
		seen[subject.ID] = true
		names := graphStageNames(source, subject.Name)
		option := graphStageOption{Handle: handle, Kind: subject.Kind, Name: subject.Name}
		for _, alias := range historical[subject.ID] {
			for _, spelling := range graphStageNames(source, alias) {
				if id, exact := declared[spelling]; exact && id != subject.ID {
					continue
				}
				if (spelling == alias || declarations[spelling] == alias) && !slices.Contains(names, spelling) {
					option.Aliases = append(option.Aliases, spelling)
				}
			}
		}
		slices.Sort(option.Aliases)
		option.Aliases = slices.Compact(option.Aliases)
		known[handle] = graphStageEndpoint{id: subject.ID, names: append(names, option.Aliases...)}
		options = append(options, option)
	}
	return options, known
}

func graphStageLinks(source store.GraphCitationSource, known map[string]graphStageEndpoint, drafts []graphStageLink) ([]graph.Batch, int) {
	var batches []graph.Batch
	invalid := 0
	seen := make(map[[3]string]bool, len(drafts))
	for _, draft := range drafts {
		from, to, rel := known[draft.From], known[draft.To], strings.TrimSpace(draft.Rel)
		if from.id == "" || to.id == "" || from.id == to.id || rel == "" || !graphStageQuote(source.Text, draft.Quote) ||
			!graphStageMentionsBoth(draft.Quote, from.names, to.names) {
			invalid++
			continue
		}
		key := [3]string{from.id, strings.ToLower(rel), to.id}
		if seen[key] {
			continue
		}
		seen[key] = true
		batches = append(batches, graph.Batch{StrictEvidence: true, Links: []graph.LinkInput{
			{From: from.id, To: to.id, Rel: rel, Citations: []graph.Citation{{SourceRef: source.Seq, Quote: draft.Quote}}},
		}})
	}
	return batches, invalid
}

// Read an alias only when the original text explicitly introduces it just
// after the committed name. A shortened name is never granted on its own.
func graphStageNames(source, name string) []string {
	text, lower := strings.ToLower(source), strings.ToLower(name)
	names := []string{lower}
	for _, witness := range graphStageNameSpans(text, lower) {
		if alias := graphStageAliasAt(strings.TrimSpace(text[witness[1]:])); alias != "" {
			names = append(names, alias)
		}
	}
	return names
}

func graphStageAliasAt(text string) string {
	var alias string
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}} {
		if body, ok := strings.CutPrefix(text, pair[0]); ok {
			var closed bool
			if alias, _, closed = strings.Cut(body, pair[1]); !closed {
				return ""
			}
			break
		}
	}
	for _, mark := range []string{"called ", "also known as ", "hereafter called ", "aka ", "下文简称", "以下简称", "简称为", "简称", "别名"} {
		if name, ok := strings.CutPrefix(strings.TrimSpace(alias), mark); ok {
			for _, suffix := range []string{" in ", ",", "，"} {
				name, _, _ = strings.Cut(name, suffix)
			}
			return strings.Trim(name, " \t:：\"'“”‘’「」『』")
		}
	}
	return ""
}

func graphStageMentionsBoth(quote string, from, to []string) bool {
	text := strings.ToLower(quote)
	for _, left := range from {
		for _, right := range to {
			for _, a := range graphStageNameSpans(text, left) {
				for _, b := range graphStageNameSpans(text, right) {
					if a[1] <= b[0] || b[1] <= a[0] {
						return true
					}
				}
			}
		}
	}
	return false
}

// A name can neighbor CJK text without spaces. For ASCII names and addresses
// avoid matching a fragment inside a different identifier.
func graphStageNameSpans(text, name string) [][2]int {
	var spans [][2]int
	if name == "" {
		return spans
	}
	isASCIIWord := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_'
	}
	for cursor := 0; cursor < len(text); {
		start := strings.Index(text[cursor:], name)
		if start < 0 {
			break
		}
		start += cursor
		end := start + len(name)
		left := start == 0 || !isASCIIWord(text[start-1]) || !isASCIIWord(name[0])
		right := end == len(text) || !isASCIIWord(text[end]) || !isASCIIWord(name[len(name)-1])
		if left && right {
			spans = append(spans, [2]int{start, end})
		}
		cursor = end
	}
	return spans
}
