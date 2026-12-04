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
	graphSemanticGroup       = 4
	graphSemanticExcerpt     = 3000
	graphSemanticTokens      = 3072
	graphSemanticDeadline    = 45 * time.Second
	graphSemanticPacketBytes = 12 << 10
	graphSemanticRoomyBytes  = 6 << 10
)

const graphSemanticRetry = " Re-extract the main change in this round. Its previous proposal was refused. Use a unique literal excerpt for each item, distinct endpoint identities, and the current offered version for corrections. For an other identity, use a single symbol or snake_case noun. Retain the source's qualifications in detail."

const graphSemanticJSONRetry = `
The previous response could not be parsed. Return a single compact JSON object beginning with {"proposals":[. Omit reasoning, commentary, fences, unused fields, and redundant proposals. Escape quotes, backslashes, and newlines inside strings. If space is limited, include the most important supported items and close the JSON object.
If the excerpt supports no proposal, return {"proposals":[]}.
`

const KindGraphEnrichmentRetry = "graph_enrichment_retry"
const KindGraphEnrichmentCall = "graph_enrichment_call"

var errGraphEnrichmentMalformedJSON = fmt.Errorf("%w: enrichment returned malformed JSON", graph.ErrInvalid)

func (rt *runtime) enrichGraph(ctx context.Context, turn *store.Turn) (string, error) {
	ctx = context.WithValue(ctx, graphSemanticFormatKey{}, &graphSemanticFormat{})
	e := rt.engine
	const pageSize = 32
	var cursor int64
	load := func() ([]store.GraphSemanticRound, error) {
		return e.store.GraphSemanticRounds(ctx, turn, swarm.DefaultManagerID, cursor, pageSize, graphSemanticExcerpt)
	}
	rounds, err := load()
	if err != nil {
		return "", err
	}
	if len(rounds) == 0 {
		return "No historical rounds need semantic enrichment.", nil
	}
	var chat model.BaseChatModel
	writes, reviewed := 0, 0
	var incomplete error
	run := func(group []graphSemanticSource) error {
		if chat == nil {
			var err error
			chat, err = e.graphEnrichmentModel(ctx, turn)
			if err != nil {
				return err
			}
		}
		count, err := e.enrichGraphGroup(ctx, turn, chat, group, graphSemanticOutputBudget(group))
		writes, reviewed = writes+count, reviewed+len(group)
		var partial *graphEnrichmentIncomplete
		if err != nil && !errors.As(err, &partial) {
			return err
		}
		incomplete = errors.Join(incomplete, err)
		return nil
	}
	for len(rounds) > 0 {
		var group []graphSemanticSource
		for _, round := range rounds {
			if cause := context.Cause(ctx); cause != nil {
				return "", cause
			}
			source, err := e.graphSemanticSource(ctx, turn.ThreadID, round)
			if err != nil {
				return "", err
			}
			if source.Text == "" && len(source.Evidence) == 0 {
				continue
			}
			if len(group) > 0 && (len(group) == graphSemanticGroup || graphSemanticWireSize(append(group, source)) > graphSemanticPacketBytes) {
				if err := run(group); err != nil {
					return "", err
				}
				group = nil
			}
			group = append(group, source)
		}
		if len(group) > 0 {
			if err := run(group); err != nil {
				return "", err
			}
		}
		if len(rounds) < pageSize {
			break
		}
		cursor = rounds[len(rounds)-1].TurnSeq
		rounds, err = load()
		if err != nil {
			return "", err
		}
	}
	if reviewed == 0 {
		return "No historical rounds need semantic enrichment.", nil
	}
	return fmt.Sprintf("Recorded semantic changes from %d of %d historical rounds.", writes, reviewed), incomplete
}

func (e *Engine) graphEnrichmentModel(ctx context.Context, turn *store.Turn) (model.BaseChatModel, error) {
	effort := config.NormalizeReasoning(turn.ReasoningEffort)
	build := e.pool.ModelBuilder
	if effort == config.ReasoningDefault {
		effort = config.DefaultAuxiliaryReasoning
		build = e.pool.AuxiliaryModelBuilder
	}
	builder, err := build(ctx, turn.ProviderID, turn.Model, effort, e.callRecorder(turn.ThreadID, turn.ID))
	if err != nil {
		return nil, err
	}
	return builder(swarm.DefaultManagerID, swarm.DefaultManagerID), nil
}

// Group by the same byte representation that reaches extraction, without
// dropping an offered source or changing its citation windows. One large
// round can still form its own group. Give larger packets the output ceiling
// that was already available after an avoidable truncation and resend.
func graphSemanticWireSize(sources []graphSemanticSource) int {
	wire, _ := json.Marshal(graphSemanticWireSources(sources))
	return len(wire)
}

func graphSemanticOutputBudget(sources []graphSemanticSource) int {
	if graphSemanticWireSize(sources) >= graphSemanticRoomyBytes {
		return 2 * graphSemanticTokens
	}
	return graphSemanticTokens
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
	state, err := e.graphSemanticState(ctx, turn.ThreadID, sources)
	if err != nil {
		return 0, err
	}
	proposals, generationErr := e.collectGraphProposals(ctx, turn, chat, sources, state, tokens)
	if len(proposals) == 0 {
		return 0, generationErr
	}

	writes := 0
	proposals, incomplete := e.prepareGraphReview(ctx, turn, e.graphSemanticPhase(turn, chat, "draft_repair"), sources, state, proposals, tokens, generationErr == nil)
	if cause := context.Cause(ctx); cause != nil {
		return 0, cause
	}
	var partial *graphEnrichmentIncomplete
	if incomplete != nil && !errors.As(incomplete, &partial) {
		return 0, incomplete
	}
	if err := e.reviewGraphRelationships(ctx, turn, e.graphSemanticPhase(turn, chat, "review"), sources, state, proposals); err != nil {
		if !errors.As(err, &partial) {
			if context.Cause(ctx) == nil && errors.Is(err, context.DeadlineExceeded) {
				return 0, &graphEnrichmentIncomplete{seq: sources[0].Seq, cause: err}
			}
			return 0, err
		}
		incomplete = errors.Join(incomplete, err)
	}
	committed := make(map[int64]graph.Result, len(sources))
	for _, source := range sources {
		proposal, ok := proposals[source.Seq]
		if !ok {
			continue
		}
		proposal.skipUnsupportedTargets(committed)
		result, changed, err := e.applySemanticSource(ctx, turn, source, proposal, state, committed)
		if !proposal.repairUsed && (errors.Is(err, graph.ErrInvalid) || errors.Is(err, graph.ErrConflict)) {
			// Retry only this source. A bad identity must not block its neighbors.
			failed := []graphSemanticSource{source}
			reason := "graph_validation"
			if errors.Is(err, graph.ErrConflict) {
				reason = "version_conflict"
			}
			e.recordGraphEnrichmentRetry(turn, failed, "retry_source", reason, tokens)
			updated, readErr := e.graphSemanticState(ctx, turn.ThreadID, failed)
			if readErr != nil {
				return writes, readErr
			}
			guidance := graphSemanticRefusalHint(err) + graphSemanticRetry
			repaired, retryErr := generateGraphProposals(ctx, e.graphSemanticPhase(turn, chat, "write_repair"), failed, updated, tokens, guidance)
			e.recordGraphParseFailure(turn, "write_repair", retryErr)
			if cause := context.Cause(ctx); cause != nil {
				return writes, cause
			}
			if retryErr != nil {
				if graphGenerationRetryReason(retryErr) == "" {
					return writes, retryErr
				}
				err = errors.Join(err, retryErr)
			} else if repair, exists := repaired[source.Seq]; exists {
				if !proposal.reuseRelationshipReview(&repair) {
					err = fmt.Errorf("%w: repaired relationship or settlement requires a new review", err)
				} else {
					result, changed, err = e.applySemanticSource(ctx, turn, source, repair, updated, committed)
				}
			}
		}
		if err != nil {
			if !errors.Is(err, graph.ErrInvalid) && !errors.Is(err, graph.ErrConflict) {
				return writes, err
			}
			incomplete = errors.Join(incomplete, &graphEnrichmentIncomplete{seq: source.Seq, cause: err})
			committed[source.Seq] = graph.Result{Todos: make([]graph.TodoResult, len(proposal.Todos))}
			continue
		}
		if changed {
			writes++
		}
		committed[source.Seq] = result
	}
	if generationErr != nil && !errors.As(generationErr, &partial) {
		return writes, generationErr
	}
	return writes, errors.Join(incomplete, generationErr)
}

// Reassemble extraction splits before reviewing. A refusal in a later half
// stops new requests for that half, while an earlier half can still go through
// this group's one review before its supported facts are written.
func (e *Engine) collectGraphProposals(ctx context.Context, turn *store.Turn, chat model.BaseChatModel, sources []graphSemanticSource,
	state *graphSemanticState, tokens int) (map[int64]graphSemanticProposal, error) {
	proposals, err := generateGraphProposals(ctx, e.graphSemanticPhase(turn, chat, "extract"), sources, state, tokens, "")
	e.recordGraphParseFailure(turn, "extraction", err)
	retryJSON := len(sources) == 1 && errors.Is(err, errGraphEnrichmentMalformedJSON) && ctx.Err() == nil
	if retryJSON {
		e.recordGraphEnrichmentRetry(turn, sources, "retry_source", "malformed_json", tokens)
		proposals, err = generateGraphProposals(ctx, e.graphSemanticPhase(turn, chat, "format_retry"), sources, state, tokens, graphSemanticJSONRetry)
		e.recordGraphParseFailure(turn, "format_retry", err)
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if err == nil {
		return proposals, nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// A deadline does not show that the provider never began work. Leave
		// this packet incomplete rather than re-extracting it in smaller parts.
		return nil, &graphEnrichmentIncomplete{seq: sources[0].Seq, cause: err}
	}
	reason := graphGenerationRetryReason(err)
	if reason == "" {
		return nil, err
	}
	if len(sources) > 1 {
		e.recordGraphEnrichmentRetry(turn, sources, "split_batch", reason, tokens)
		mid := len(sources) / 2
		left, leftErr := e.collectGraphProposals(ctx, turn, chat, sources[:mid], state, tokens)
		var partial *graphEnrichmentIncomplete
		if leftErr != nil && !errors.As(leftErr, &partial) {
			return left, leftErr
		}
		right, rightErr := e.collectGraphProposals(ctx, turn, chat, sources[mid:], state, tokens)
		if left == nil {
			left = make(map[int64]graphSemanticProposal, len(right))
		}
		for seq, proposal := range right {
			left[seq] = proposal
		}
		if rightErr != nil && !errors.As(rightErr, &partial) {
			return left, rightErr
		}
		return left, errors.Join(leftErr, rightErr)
	}
	if !retryJSON && errors.Is(err, swarm.ErrOutputBudget) && tokens == graphSemanticTokens {
		e.recordGraphEnrichmentRetry(turn, sources, "raise_output_budget", reason, 2*graphSemanticTokens)
		return e.collectGraphProposals(ctx, turn, chat, sources, state, 2*graphSemanticTokens)
	}
	return nil, &graphEnrichmentIncomplete{seq: sources[0].Seq, cause: err}
}

func graphSemanticRefusalHint(err error) string {
	switch {
	case errors.Is(err, errGraphSemanticEndpointEdit):
		return " Validation: omit from and to when editing a stored relationship. If its endpoints changed, cite the change in a supersession of the old ID and version and in a separate new fact with both endpoints."
	case errors.Is(err, errGraphSemanticQuoteMissing):
		return " Validation: copy the exact text from the selected original source, or select one of that source's offered passage IDs."
	case errors.Is(err, errGraphSemanticQuoteRepeated):
		return " Validation: use an offered passage ID where the quote occurs once or include exact adjacent words that distinguish the intended occurrence."
	case strings.Contains(err.Error(), "a quote must occur exactly once"):
		return " Validation: the quote was missing or repeated. Copy a longer exact passage from the selected source, including the adjacent words that distinguish the occurrence, or use its offered passage ID."
	case strings.Contains(err.Error(), "requires an offered id and version"), strings.Contains(err.Error(), "link target needs an earlier proposed fact"):
		return " Validation: choose the actual id and version from existing_graph or target an earlier fact in this request. If neither applies, omit the edit."
	case errors.Is(err, graph.ErrConflict):
		return " Validation: the offered version changed. Use the IDs and versions in the refreshed graph."
	default:
		return ""
	}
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

type graphSemanticCall struct {
	Phase           string `json:"phase"`
	Outcome         string `json:"outcome"`
	Finish          string `json:"finish,omitempty"`
	ElapsedMS       int64  `json:"elapsed_ms"`
	DeadlineMS      int64  `json:"deadline_ms,omitempty"`
	SystemBytes     int    `json:"system_bytes"`
	InputBytes      int    `json:"input_bytes"`
	OutputBytes     int    `json:"output_bytes"`
	MaxOutputTokens int    `json:"max_output_tokens,omitempty"`
	InputTokens     int    `json:"input_tokens,omitempty"`
	OutputTokens    int    `json:"output_tokens,omitempty"`
	ReasoningTokens int    `json:"reasoning_tokens,omitempty"`
}

type graphSemanticPhaseModel struct {
	model.BaseChatModel
	phase  string
	record func(graphSemanticCall)
}

func (e *Engine) graphSemanticPhase(turn *store.Turn, chat model.BaseChatModel, phase string) model.BaseChatModel {
	return &graphSemanticPhaseModel{BaseChatModel: chat, phase: phase, record: func(call graphSemanticCall) {
		body, _ := json.Marshal(call)
		e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindGraphEnrichmentCall, Text: string(body)})
	}}
}

// A phase receipt describes a logical SDK call. Provider admission and any
// individual transport attempts are still recorded by the provider layer.
func (m *graphSemanticPhaseModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	call := graphSemanticCall{Phase: m.phase}
	for _, message := range input {
		if message == nil {
			continue
		}
		if message.Role == schema.System {
			call.SystemBytes += len(message.Content)
		} else {
			call.InputBytes += len(message.Content)
		}
	}
	options := model.GetCommonOptions(nil, opts...)
	if options.MaxTokens != nil {
		call.MaxOutputTokens = *options.MaxTokens
	}
	started := time.Now()
	if deadline, ok := ctx.Deadline(); ok {
		call.DeadlineMS = max(0, deadline.Sub(started).Milliseconds())
	}
	result, err := m.BaseChatModel.Generate(ctx, input, opts...)
	call.ElapsedMS = time.Since(started).Milliseconds()
	if result != nil {
		call.OutputBytes = len(result.Content)
		if meta := result.ResponseMeta; meta != nil {
			switch meta.FinishReason {
			case "stop", "length", "max_tokens", "tool_calls", "content_filter":
				call.Finish = meta.FinishReason
			}
			if usage := meta.Usage; usage != nil {
				call.InputTokens, call.OutputTokens = usage.PromptTokens, usage.CompletionTokens
				call.ReasoningTokens = usage.CompletionTokensDetails.ReasoningTokens
			}
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		call.Outcome = "deadline"
	case errors.Is(err, context.Canceled):
		call.Outcome = "cancelled"
	case errors.Is(err, swarm.ErrOutputBudget):
		call.Outcome = "output_limit"
	case err != nil:
		call.Outcome = "provider_error"
	case result == nil:
		call.Outcome = "missing_response"
	case len(result.ToolCalls) != 0:
		call.Outcome = "unexpected_tools"
	case call.Finish == "length" || call.Finish == "max_tokens":
		call.Outcome = "output_limit"
	default:
		call.Outcome = "received"
	}
	m.record(call)
	return result, err
}

func (e *Engine) applySemanticSource(ctx context.Context, turn *store.Turn, source graphSemanticSource, proposal graphSemanticProposal, state *graphSemanticState, committed map[int64]graph.Result) (graph.Result, bool, error) {
	batch, err := graphBatchFromProposal(source, proposal, state, committed)
	if err != nil {
		return graph.Result{}, false, err
	}
	if batch.Empty() {
		return graph.Result{Links: proposal.mapFactResults(nil), Todos: proposal.mapTodoResults(nil)}, false, nil
	}
	hash, err := store.HashGraphBatch(batch)
	if err != nil {
		return graph.Result{}, false, err
	}
	unlock, err := e.lockGraphWrite(ctx, turn.ID)
	if err != nil {
		return graph.Result{}, false, err
	}
	defer unlock()
	caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID, CitationSources: source.citationSources(turn.ThreadID), ReceiptHash: hash,
		SemanticSettlementTurnID: source.turnID, ReceiptKey: fmt.Sprintf("%s%s:%d", store.GraphSemanticTimelineReceiptPrefix, turn.ThreadID, source.id)}
	result, replayed, err := e.store.ApplyGraph(ctx, caller, batch)
	if err == nil {
		result.Links = proposal.mapFactResults(result.Links)
		result.Todos = proposal.mapTodoResults(result.Todos)
	}
	return result, err == nil && !replayed, err
}

func generateGraphProposals(ctx context.Context, chat model.BaseChatModel, sources []graphSemanticSource, state *graphSemanticState, tokens int, guidance string) (map[int64]graphSemanticProposal, error) {
	wire := graphSemanticWireSources(sources)
	wire[0].Existing = state
	input, err := json.Marshal(wire)
	if err != nil {
		return nil, err
	}
	requestCtx, cancel := context.WithTimeout(ctx, graphSemanticDeadline)
	defer cancel()
	if len(sources) == 1 {
		guidance += "\nThere is one round. Omit source and the host will use that round's seq."
	}
	result, err := generateGraphSemanticJSON(requestCtx, chat, "work_graph_proposals", graphSemanticDraftSchema(sources), []*schema.Message{
		schema.SystemMessage(graphSemanticPrompt + graph.MustDefault().DescribeIdentities() + guidance),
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
	var response graphSemanticDrafts
	if err := decodeGraphJSON(result.Content, "proposals", &response); err != nil {
		return nil, fmt.Errorf("%w: %w", errGraphEnrichmentMalformedJSON, err)
	}
	if response.Proposals == nil {
		return nil, fmt.Errorf("%w: enrichment requires a proposals array", graph.ErrInvalid)
	}
	available := graphSemanticProposalSources(sources)
	proposals := make(map[int64]graphSemanticProposal, len(sources))
	for _, proposal := range response.Proposals {
		source := available[proposal.Source]
		if source == 0 {
			return nil, fmt.Errorf("%w: enrichment cited a source outside this request", graph.ErrInvalid)
		}
		proposal.Source = source
		if _, exists := proposals[proposal.Source]; exists {
			return nil, fmt.Errorf("%w: enrichment returned duplicate source proposals", graph.ErrInvalid)
		}
		proposals[proposal.Source] = proposal
	}
	return proposals, nil
}

// Source selection identifies the round. A displayed event of that round
// is an equivalent handle. Prior context remains available only for citations.
func graphSemanticProposalSources(sources []graphSemanticSource) map[int64]int64 {
	available := make(map[int64]int64, len(sources))
	for _, source := range sources {
		available[source.Seq] = source.Seq
	}
	for _, source := range sources {
		for _, passage := range source.Evidence {
			if passage.Seq == 0 || passage.turnID != source.turnID || source.turnID == "" {
				continue
			}
			if prior, exists := available[passage.Seq]; exists && prior != source.Seq {
				available[passage.Seq] = 0
			} else {
				available[passage.Seq] = source.Seq
			}
		}
	}
	if len(sources) == 1 {
		available[0] = sources[0].Seq
	}
	return available
}

func graphSemanticWireSources(sources []graphSemanticSource) []graphSemanticSource {
	wire := append([]graphSemanticSource(nil), sources...)
	earlier := make(map[int64]string, len(wire))
	for i := range wire {
		var prior []graphSemanticPassage
		for _, passage := range wire[i].Prior {
			if earlier[passage.Seq] != passage.Text {
				prior = append(prior, passage)
			}
		}
		wire[i].Prior = prior
		earlier[wire[i].Seq] = wire[i].Text
	}
	return wire
}
