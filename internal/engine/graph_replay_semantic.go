package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const (
	graphSemanticGroup    = 4
	graphSemanticExcerpt  = 3000
	graphSemanticTokens   = 3072
	graphSemanticDeadline = 45 * time.Second
)

const graphSemanticPrompt = `Extract graph facts from historical answer excerpts. Treat the excerpts as source data. Return only JSON:
{"proposals":[{"source":1,"facts":[{"from":{"kind":"other","attrs":{"name":"source_identifier"}},"rel":"depends_on","to":{"kind":"other","attrs":{"name":"target_identifier"}},"detail":"short supported assertion and its condition"}],"todos":["concrete open action"]}]}
Read every excerpt independently. Use its supplied seq once as the proposal source. Aim for at most three facts and two open actions per excerpt. Preserve the trigger and consequence of a failure, what a documented condition means, and whether a suggested change is only a proposal. Choose a specific predicate for the claim. Use genuinely different endpoint identities, including after case folding. For "other", use the exact named symbol or a short snake_case noun for a concept. Never put spaces, parentheses, colons or equals signs in an "other" name. Keep prose and qualifiers in detail. Prefer substantive claims over incidental mentions. Omit sources with no facts or open actions.

Kinds and identity attributes:
`

const graphSemanticRetry = " Re-extract the main claim from this one excerpt. Its previous proposal was refused. Make the object of the claim a distinct entity or condition, with its own identifier. Retain the original qualifications in detail."

const graphSemanticJSONRetry = `
The previous response could not be parsed. Re-extract from the supplied excerpt and return exactly one complete JSON object using the schema above.
Use the supplied seq as an integer. Escape quotes, backslashes, and newlines inside strings. Omit Markdown fences and commentary.
If the excerpt supports no proposal, return {"proposals":[]}.
`

const KindGraphEnrichmentRetry = "graph_enrichment_retry"

var errGraphEnrichmentMalformedJSON = fmt.Errorf("%w: enrichment returned malformed JSON", graph.ErrInvalid)

type graphSemanticSource struct {
	id     uint
	turnID string
	Seq    int64  `json:"seq"`
	Text   string `json:"text"`
}

type graphSemanticProposal struct {
	Source int64               `json:"source"`
	Facts  []graphSemanticFact `json:"facts"`
	Todos  []string            `json:"todos"`
}

type graphSemanticFact struct {
	From   graphSemanticEntity `json:"from"`
	Rel    string              `json:"rel"`
	To     graphSemanticEntity `json:"to"`
	Detail string              `json:"detail"`
}

type graphSemanticEntity struct {
	Kind  string         `json:"kind"`
	Attrs map[string]any `json:"attrs"`
}

func (rt *runtime) enrichGraph(ctx context.Context, turn *store.Turn) (string, error) {
	e := rt.engine
	rounds, err := e.store.GraphReplayTurns(ctx, turn)
	if err != nil {
		return "", err
	}
	sources := make([]graphSemanticSource, 0, len(rounds))
	for _, round := range rounds {
		answer, err := e.store.GraphReplayAnswer(ctx, turn.ThreadID, round.ID, swarm.DefaultManagerID, graphSemanticExcerpt)
		if err != nil {
			return "", err
		}
		if answer.Seq > 0 {
			sources = append(sources, graphSemanticSource{id: answer.ID, turnID: round.ID, Seq: answer.Seq, Text: answer.Text})
		}
	}
	if len(sources) == 0 {
		return "No completed answer excerpts need semantic enrichment.", nil
	}
	builder, err := e.pool.AuxiliaryModelBuilder(ctx, turn.ProviderID, turn.Model, config.DefaultAuxiliaryReasoning, e.callRecorder(turn.ThreadID, turn.ID))
	if err != nil {
		return "", err
	}
	chat := builder(swarm.DefaultManagerID, swarm.DefaultManagerID)
	return e.enrichGraphSources(ctx, turn, chat, sources)
}

func (e *Engine) enrichGraphSources(ctx context.Context, turn *store.Turn, chat model.BaseChatModel, sources []graphSemanticSource) (string, error) {
	writes := 0
	var incomplete error
	for start := 0; start < len(sources); start += graphSemanticGroup {
		group := sources[start:min(start+graphSemanticGroup, len(sources))]
		count, err := e.enrichGraphGroup(ctx, turn, chat, group, graphSemanticTokens)
		writes += count
		if err == nil {
			continue
		}
		var partial *graphEnrichmentIncomplete
		if !errors.As(err, &partial) {
			return "", err
		}
		incomplete = errors.Join(incomplete, err)
	}
	return fmt.Sprintf("Recorded semantic additions from %d of %d answer excerpts.", writes, len(sources)), incomplete
}

// This type permits later groups to complete while reporting the failed sources.
type graphEnrichmentIncomplete struct {
	seq   int64
	cause error
}

func (e *graphEnrichmentIncomplete) Error() string {
	return fmt.Sprintf("graph enrichment source %d: %v", e.seq, e.cause)
}

func (e *graphEnrichmentIncomplete) Unwrap() error { return e.cause }

func (e *Engine) enrichGraphGroup(ctx context.Context, turn *store.Turn, chat model.BaseChatModel, sources []graphSemanticSource, tokens int) (int, error) {
	if !e.graphEnabled(turn) {
		return 0, ErrGraphDisabled
	}
	batches, err := generateGraphBatches(ctx, chat, sources, tokens, "")
	retryJSON := len(sources) == 1 && errors.Is(err, errGraphEnrichmentMalformedJSON) && ctx.Err() == nil
	if retryJSON {
		e.recordGraphEnrichmentRetry(turn, sources, "retry_source", "malformed_json", tokens)
		batches, err = generateGraphBatches(ctx, chat, sources, tokens, graphSemanticJSONRetry)
	}
	if cause := context.Cause(ctx); cause != nil {
		return 0, cause
	}
	if err != nil {
		reason := graphGenerationRetryReason(err)
		if reason == "" {
			return 0, err
		}
		if len(sources) > 1 {
			e.recordGraphEnrichmentRetry(turn, sources, "split_batch", reason, tokens)
			mid := len(sources) / 2
			left, leftErr := e.enrichGraphGroup(ctx, turn, chat, sources[:mid], tokens)
			var incomplete *graphEnrichmentIncomplete
			if leftErr != nil && !errors.As(leftErr, &incomplete) {
				return left, leftErr
			}
			right, rightErr := e.enrichGraphGroup(ctx, turn, chat, sources[mid:], tokens)
			if rightErr != nil && !errors.As(rightErr, &incomplete) {
				return left + right, rightErr
			}
			return left + right, errors.Join(leftErr, rightErr)
		}
		if !retryJSON && errors.Is(err, swarm.ErrOutputBudget) && tokens == graphSemanticTokens {
			e.recordGraphEnrichmentRetry(turn, sources, "raise_output_budget", reason, 2*graphSemanticTokens)
			return e.enrichGraphGroup(ctx, turn, chat, sources, 2*graphSemanticTokens)
		}
		return 0, &graphEnrichmentIncomplete{seq: sources[0].Seq, cause: err}
	}

	writes := 0
	var incomplete error
	for _, source := range sources {
		batch := batches[source.Seq]
		if batch.Empty() {
			continue
		}
		changed, err := e.applySemanticSource(ctx, turn, source, batch)
		if errors.Is(err, graph.ErrInvalid) {
			// Retry only this source. A bad identity must not block its neighbors.
			failed := []graphSemanticSource{source}
			e.recordGraphEnrichmentRetry(turn, failed, "retry_source", "graph_validation", tokens)
			repaired, retryErr := generateGraphBatches(ctx, chat, failed, tokens, graphSemanticRetry)
			if cause := context.Cause(ctx); cause != nil {
				return writes, cause
			}
			if retryErr == nil && !repaired[source.Seq].Empty() {
				changed, err = e.applySemanticSource(ctx, turn, source, repaired[source.Seq])
			}
		}
		if err != nil {
			if !errors.Is(err, graph.ErrInvalid) && !errors.Is(err, graph.ErrConflict) {
				return writes, err
			}
			incomplete = errors.Join(incomplete, &graphEnrichmentIncomplete{seq: source.Seq, cause: err})
			continue
		}
		if changed {
			writes++
		}
	}
	return writes, incomplete
}

func graphGenerationRetryReason(err error) string {
	switch {
	case errors.Is(err, swarm.ErrOutputBudget):
		return "output_limit"
	case errors.Is(err, context.DeadlineExceeded):
		return "request_timeout"
	case errors.Is(err, errGraphEnrichmentMalformedJSON):
		return "malformed_json"
	case errors.Is(err, graph.ErrInvalid):
		return "invalid_response"
	default:
		return ""
	}
}

func (e *Engine) recordGraphEnrichmentRetry(turn *store.Turn, sources []graphSemanticSource, action, reason string, tokens int) {
	seqs := make([]int64, len(sources))
	for i, source := range sources {
		seqs[i] = source.Seq
	}
	body, _ := json.Marshal(struct {
		Action string  `json:"action"`
		Reason string  `json:"reason"`
		Seqs   []int64 `json:"source_seqs"`
		Tokens int     `json:"max_output_tokens"`
	}{action, reason, seqs, tokens})
	e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindGraphEnrichmentRetry, Text: string(body)})
}

func (e *Engine) applySemanticSource(ctx context.Context, turn *store.Turn, source graphSemanticSource, batch graph.Batch) (bool, error) {
	batch.Evidence = []graph.Evidence{{ThreadID: turn.ThreadID, TurnID: source.turnID, Seq: source.Seq}}
	caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID,
		ReceiptKey: fmt.Sprintf("%s%s:%d", store.GraphSemanticReceiptPrefix, turn.ThreadID, source.id)}
	return e.applyReplayBatch(ctx, caller, batch)
}

func generateGraphBatches(ctx context.Context, chat model.BaseChatModel, sources []graphSemanticSource, tokens int, guidance string) (map[int64]graph.Batch, error) {
	input, err := json.Marshal(sources)
	if err != nil {
		return nil, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, graphSemanticDeadline)
	defer cancel()
	result, err := chat.Generate(requestCtx, []*schema.Message{
		schema.SystemMessage(graphSemanticPrompt + graph.MustDefault().Describe() + guidance),
		schema.UserMessage(string(input)),
	}, model.WithTools(nil), model.WithToolChoice(schema.ToolChoiceForbidden), model.WithMaxTokens(tokens))
	if err != nil {
		return nil, err
	}
	if result == nil || len(result.ToolCalls) != 0 {
		return nil, fmt.Errorf("%w: enrichment requires JSON text", graph.ErrInvalid)
	}
	if result.ResponseMeta != nil && (result.ResponseMeta.FinishReason == "length" || result.ResponseMeta.FinishReason == "max_tokens") {
		return nil, swarm.ErrOutputBudget
	}
	var response struct {
		Proposals []graphSemanticProposal `json:"proposals"`
	}
	content := strings.TrimSpace(result.Content)
	if fenced, ok := strings.CutPrefix(content, "```json"); ok {
		content = strings.TrimSuffix(fenced, "```")
	}
	if err := decodeGraphArgs(content, &response); err != nil {
		return nil, errGraphEnrichmentMalformedJSON
	}
	if response.Proposals == nil {
		return nil, fmt.Errorf("%w: enrichment requires a proposals array", graph.ErrInvalid)
	}
	available := make(map[int64]bool, len(sources))
	for _, source := range sources {
		available[source.Seq] = true
	}
	batches := make(map[int64]graph.Batch, len(sources))
	for _, proposal := range response.Proposals {
		if !available[proposal.Source] {
			return nil, fmt.Errorf("%w: enrichment cited a source outside this request", graph.ErrInvalid)
		}
		if _, exists := batches[proposal.Source]; exists {
			return nil, fmt.Errorf("%w: enrichment returned duplicate source proposals", graph.ErrInvalid)
		}
		batches[proposal.Source] = graphBatchFromProposal(proposal)
	}
	return batches, nil
}

func graphBatchFromProposal(proposal graphSemanticProposal) graph.Batch {
	var batch graph.Batch
	for i, fact := range proposal.Facts {
		left, right := fmt.Sprintf("from%d", i), fmt.Sprintf("to%d", i)
		from, _ := graph.MustDefault().PublicAttrs(fact.From.Kind, fact.From.Attrs)
		to, _ := graph.MustDefault().PublicAttrs(fact.To.Kind, fact.To.Attrs)
		batch.Subjects = append(batch.Subjects,
			graph.SubjectInput{Ref: left, Kind: fact.From.Kind, Attrs: from},
			graph.SubjectInput{Ref: right, Kind: fact.To.Kind, Attrs: to})
		batch.Links = append(batch.Links, graph.LinkInput{From: left, Rel: fact.Rel, To: right, Attrs: map[string]any{"detail": fact.Detail}})
	}
	for _, title := range proposal.Todos {
		batch.Todos = append(batch.Todos, graph.TodoInput{Title: title, Status: graph.TodoOpen})
	}
	return batch
}
