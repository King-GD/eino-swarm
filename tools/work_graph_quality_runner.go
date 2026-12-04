//go:build ignore

// Build this exact file against both checked-out engine versions. It seeds
// isolated storage and uses the normal graph and turn HTTP handlers.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

type inputCase struct {
	ID    string      `json:"id"`
	Lane  string      `json:"lane"`
	Turns []inputTurn `json:"turns"`
}

type inputTurn struct {
	UserText string       `json:"user_text"`
	Final    string       `json:"final"`
	Status   string       `json:"status"`
	Events   []inputEvent `json:"events"`
}

type inputEvent struct {
	ID   string `json:"id"`
	Seq  int64  `json:"seq"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Tool string `json:"tool"`
	Call string `json:"tool_call_id"`
	Err  string `json:"err"`
}

type runUsage struct {
	Requests int  `json:"requests"`
	Input    *int `json:"input_tokens"`
	Output   *int `json:"output_tokens"`
}

// Decode only the stage summary. The engine event is stored as text, but
// raw trace text, prompts, provider bodies and turn IDs never enter this field.
type graphEnrichmentCallReceipt struct {
	Phase           string `json:"phase"`
	Outcome         string `json:"outcome"`
	Finish          string `json:"finish,omitempty"`
	ElapsedMS       *int64 `json:"elapsed_ms"`
	DeadlineMS      *int64 `json:"deadline_ms,omitempty"`
	SystemBytes     *int64 `json:"system_bytes,omitempty"`
	InputBytes      *int64 `json:"input_bytes,omitempty"`
	OutputBytes     *int64 `json:"output_bytes,omitempty"`
	MaxOutputTokens *int64 `json:"max_output_tokens,omitempty"`
	InputTokens     *int64 `json:"input_tokens,omitempty"`
	OutputTokens    *int64 `json:"output_tokens,omitempty"`
	ReasoningTokens *int64 `json:"reasoning_tokens,omitempty"`
}

type observation struct {
	Case                           string                                  `json:"case"`
	Route                          string                                  `json:"route"`
	Arm                            string                                  `json:"arm"`
	Repeat                         int                                     `json:"repeat"`
	Status                         string                                  `json:"status"`
	InputSHA                       string                                  `json:"input_sha256"`
	BinarySHA                      string                                  `json:"binary_sha256"`
	BudgetSHA                      string                                  `json:"budget_sha256"`
	ModelVersion                   string                                  `json:"model_version"`
	SemanticReasoning              string                                  `json:"semantic_reasoning,omitempty"`
	GraphOwner                     string                                  `json:"graph_owner"`
	Graph                          json.RawMessage                         `json:"graph,omitempty"`
	EventSequences                 map[string]int64                        `json:"event_sequences"`
	EventTexts                     map[string]string                       `json:"event_texts"`
	EventIdentity                  map[string]map[string]string            `json:"event_identities"`
	Usage                          runUsage                                `json:"usage"`
	FirstFact                      *int64                                  `json:"first_fact_ms"`
	Elapsed                        int64                                   `json:"elapsed_ms"`
	Reason                         string                                  `json:"reason,omitempty"`
	Transport                      []provider.GraphQualityTransportReceipt `json:"transport"`
	FailureKind                    string                                  `json:"failure_kind,omitempty"`
	GraphEnrichmentCalls           []graphEnrichmentCallReceipt            `json:"graph_enrichment_calls,omitempty"`
	GraphEnrichmentTraceIncomplete bool                                    `json:"graph_enrichment_trace_incomplete,omitempty"`
	graphEnrichmentTurn            string
	possibleTransportFailure       bool
}

type options struct {
	fixture, profile, arm, route, provider, model, budgetSHA string
	semanticReasoning                                        string
	repeat, maxRequests, maxInput, maxOutput                 int
	timeout                                                  time.Duration
}

var reasoningRouteName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func main() {
	var opt options
	flag.StringVar(&opt.fixture, "case", "", "one frozen input JSON case without grading labels")
	flag.StringVar(&opt.profile, "profile", "", "private existing configuration directory for the authorized route")
	flag.StringVar(&opt.arm, "arm", "", "comparison arm")
	flag.StringVar(&opt.route, "route", "", "comparison route name")
	flag.StringVar(&opt.provider, "provider", "", "exact existing provider id")
	flag.StringVar(&opt.model, "model", "", "exact existing model name")
	flag.StringVar(&opt.budgetSHA, "budget-sha256", "", "frozen shared budget identity")
	flag.Func("semantic-reasoning", "explicit thinking level on a semantic fixture", func(level string) error {
		if level == "" || config.NormalizeReasoning(level) != level {
			return errors.New("semantic reasoning level must be none, low, medium or high")
		}
		opt.semanticReasoning = level
		return nil
	})
	flag.IntVar(&opt.repeat, "repeat", 1, "paired repeat index")
	flag.IntVar(&opt.maxRequests, "max-requests", 72, "shared total model call limit")
	flag.IntVar(&opt.maxInput, "max-input-tokens", 300000, "shared total input token limit")
	flag.IntVar(&opt.maxOutput, "max-output-tokens", 40000, "shared total output token limit")
	flag.DurationVar(&opt.timeout, "timeout", 12*time.Minute, "shared time limit")
	flag.Parse()
	row := observation{Arm: opt.arm, Route: opt.route, Repeat: opt.repeat, ModelVersion: opt.provider + "/" + opt.model, BudgetSHA: opt.budgetSHA,
		Status: "infra_failure", EventSequences: map[string]int64{}, EventTexts: map[string]string{},
		EventIdentity: map[string]map[string]string{}}
	if opt.fixture == "" || opt.profile == "" || opt.arm == "" || opt.route == "" || opt.provider == "" || opt.model == "" || opt.repeat < 1 || opt.timeout <= 0 || opt.maxRequests <= 0 || opt.maxInput <= 0 || opt.maxOutput <= 0 {
		fmt.Fprintln(os.Stderr, "case, profile, arm, route, provider, model and positive budgets are required")
		os.Exit(2)
	}
	if err := runCase(opt, &row); err != nil {
		row.Status, row.FailureKind, row.Reason = "infra_failure", "runner_failure", err.Error()
	}
	row.Transport = provider.GraphQualityTransportReceipts()
	if row.Usage.Requests != len(row.Transport) {
		row.Usage.Requests = len(row.Transport)
		row.Usage.Input, row.Usage.Output = nil, nil
	}
	wireInput, wireOutput := row.keepWireUsage(row.Transport)
	if row.Status == "ok" && row.exceedsUsageBudget(opt, wireInput, wireOutput) {
		row.Status, row.FailureKind, row.Reason = "quality_failure", "product_budget", "run exceeded shared model usage budget"
	}
	if err := json.NewEncoder(os.Stdout).Encode(row); err != nil {
		os.Exit(1)
	}
}

func runCase(opt options, row *observation) error {
	input, err := os.ReadFile(opt.fixture)
	if err != nil {
		return errors.New("could not read frozen case")
	}
	var fixture inputCase
	decoder := json.NewDecoder(bytes.NewReader(input))
	if err := decoder.Decode(&fixture); err != nil || fixture.ID == "" || len(fixture.Turns) == 0 {
		return errors.New("invalid frozen case")
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(input, &fields)
	if fields["gold"] != nil || fields["forbidden"] != nil {
		return errors.New("grading labels cannot reach the runner")
	}
	if fixture.Lane != "semantic" && fixture.Lane != "ordinary" {
		return errors.New("case must select semantic or ordinary graph generation")
	}
	if opt.semanticReasoning != "" && (fixture.Lane != "semantic" || !reasoningRouteName.MatchString(opt.route)) {
		return errors.New("semantic reasoning requires a semantic fixture and a valid route name")
	}
	if fixture.Lane == "ordinary" && !tools.GraphQualityReadGuard {
		return errors.New("ordinary evaluation requires the fixture-only build overlay")
	}
	row.Case, row.InputSHA = fixture.ID, fmt.Sprintf("%x", sha256.Sum256(input))
	binary, err := os.Executable()
	if err != nil {
		return errors.New("runner executable identity unavailable")
	}
	executable, err := os.Open(binary)
	if err != nil {
		return errors.New("runner executable cannot be read")
	}
	hash := sha256.New()
	_, err = io.Copy(hash, executable)
	_ = executable.Close()
	if err != nil {
		return errors.New("runner executable cannot be hashed")
	}
	row.BinarySHA = fmt.Sprintf("%x", hash.Sum(nil))
	dir, err := os.MkdirTemp("", "zwai-graph-quality-run-")
	if err != nil {
		return errors.New("cannot create isolated data directory")
	}
	defer os.RemoveAll(dir)
	return runIsolated(opt, fixture, dir, row)
}

func runIsolated(opt options, fixture inputCase, dir string, row *observation) error {
	if err := copyPrivateFile(opt.profile, dir, "config.yaml"); err != nil {
		return errors.New("cannot copy private route profile")
	}
	account := strings.HasPrefix(opt.provider, config.AccountSourcePrefix)
	if account {
		if err := os.Mkdir(filepath.Join(dir, "remote"), 0700); err != nil {
			return errors.New("cannot create private account path")
		}
		if err := copyPrivateFile(opt.profile, dir, filepath.Join("remote", "host_token")); err != nil {
			return errors.New("authorized account route is missing its local credential")
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return errors.New("cannot load isolated route configuration")
	}
	cfg.Swarm.Graph, cfg.Swarm.AutoTitle = true, false
	cfg.Swarm.ManagerMaxIterations, cfg.Swarm.MaxCompletionTokens = 12, 4096
	cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
	cfg.TaskPanels.Enabled = new(bool)
	cfg.MCP.Servers = nil
	for i := range cfg.Models.Providers {
		cfg.Models.Providers[i].BuiltinTools = nil
	}
	cfg.Tools.Enabled = nil
	// The ordinary lane receives its fixed local read fixture. Shell, writes,
	// web, capture and external MCP never run in the evaluation engine.
	cfg.Tools.Disabled = nil
	for _, descriptor := range tools.Catalog() {
		if descriptor.Name != "read" || fixture.Lane == "semantic" {
			cfg.Tools.Disabled = append(cfg.Tools.Disabled, descriptor.Name)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pool := provider.New(cfg)
	if account {
		accountModels := remote.NewAccountModels(cfg, pool, log)
		ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		state := accountModels.Refresh(ctx)
		stop()
		if state.State != remote.AccountReady {
			return errors.New("account route did not publish an authorized catalog")
		}
	}
	if err := pool.ValidateConversationSelection(opt.provider, opt.model); err != nil {
		return errors.New("pinned model unavailable on the selected route")
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return errors.New("cannot open isolated fixture database")
	}
	defer st.Close()
	eng := engine.New(cfg, st, pool, log)
	// Optional trace collection runs after bounded shutdown cleanup, outside
	// the observed elapsed time and usage/status decisions.
	defer func() { collectGraphEnrichmentTrace(st, row) }()
	defer eng.Shutdown()
	srv, err := server.New(server.Options{Engine: eng, Logger: log, Mode: server.ModeWeb})
	if err != nil {
		return errors.New("cannot construct graph API server")
	}
	host := httptest.NewServer(srv.Handler())
	defer host.Close()
	thread, err := eng.CreateThread("Frozen graph evaluation", opt.provider, "")
	if err != nil {
		return errors.New("cannot create isolated task")
	}
	if err := st.UpdateThread(thread.ID, map[string]any{"model": opt.model}); err != nil {
		return errors.New("cannot pin conversation model")
	}
	if opt.semanticReasoning != "" {
		if err := eng.SetThreadReasoning(thread.ID, opt.semanticReasoning); err != nil {
			return errors.New("cannot set frozen semantic reasoning on isolated conversation")
		}
		row.SemanticReasoning = opt.semanticReasoning
	}
	return evaluateFixture(opt, fixture, row, st, eng, host.URL, thread.ID)
}

func copyPrivateFile(from, to, name string) error {
	data, err := os.ReadFile(filepath.Join(from, name))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(to, name), data, 0600)
}

func evaluateFixture(opt options, fixture inputCase, row *observation, st *store.Store, eng *engine.Engine, baseURL, threadID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), opt.timeout)
	defer cancel()
	started := time.Now()
	defer func() { row.Elapsed = time.Since(started).Milliseconds() }()
	var measured []string
	row.GraphOwner = threadID
	if fixture.Lane == "semantic" {
		for _, entry := range fixture.Turns {
			if err := seedTurn(st, threadID, entry, row); err != nil {
				return errors.New("cannot import frozen history")
			}
		}
		job, err := requestTurn(ctx, baseURL, threadID, "/graph/enrich", nil)
		if err != nil {
			return err
		}
		row.graphEnrichmentTurn = job.ID
		measured = append(measured, job.ID)
		row.Status = observe(ctx, st, eng, baseURL, threadID, job.ID, started, opt, measured, row)
	} else {
		for _, entry := range fixture.Turns {
			if err := installReadFixture(eng.WorkspaceDir(threadID), entry); err != nil {
				return err
			}
			job, err := requestTurn(ctx, baseURL, threadID, "/turns", map[string]string{"text": entry.UserText})
			if err != nil {
				return err
			}
			measured = append(measured, job.ID)
			row.Status = observe(ctx, st, eng, baseURL, threadID, job.ID, started, opt, measured, row)
			if err := locateOrdinaryEvidence(st, job.ID, entry, row); err != nil {
				return err
			}
			if row.Status != "ok" {
				break
			}
		}
	}
	if eng.Status(threadID).Running {
		if err := eng.Interrupt(threadID); err != nil {
			return errors.New("cannot interrupt an unfinished evaluation turn")
		}
		deadline := time.Now().Add(5 * time.Second)
		for eng.Status(threadID).Running && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if eng.Status(threadID).Running {
			return errors.New("interrupted evaluation turn did not settle")
		}
	}
	if err := readGraphUsage(st, opt, measured, row); err != nil {
		row.Status = "infra_failure"
		return err
	}
	if row.possibleTransportFailure && row.Status == "quality_failure" && verifiedTransportFailure(provider.GraphQualityTransportReceipts()) {
		row.Status, row.FailureKind = "infra_failure", "verified_transport"
	}
	return nil
}

func collectGraphEnrichmentTrace(st *store.Store, row *observation) {
	if row.graphEnrichmentTurn == "" {
		return
	}
	// Use the durable wire kind because older product builds do not export
	// its constant. Fetch just this event kind before projecting the fields.
	const kind = "graph_enrichment_call"
	events, err := st.ListEventsOfKind(row.GraphOwner, kind, 0, -1)
	if err != nil {
		row.GraphEnrichmentTraceIncomplete = true
		return
	}
	for _, event := range events {
		if event.TurnID != row.graphEnrichmentTurn {
			continue
		}
		var call graphEnrichmentCallReceipt
		if json.Unmarshal([]byte(event.Text), &call) != nil || !call.valid() {
			row.GraphEnrichmentTraceIncomplete = true
			continue
		}
		row.GraphEnrichmentCalls = append(row.GraphEnrichmentCalls, call)
	}
}

func (call graphEnrichmentCallReceipt) valid() bool {
	switch call.Phase {
	case "extract", "format_retry", "draft_repair", "review", "write_repair":
	default:
		return false
	}
	switch call.Outcome {
	case "received", "deadline", "cancelled", "provider_error", "missing_response", "unexpected_tools", "output_limit":
	default:
		return false
	}
	switch call.Finish {
	case "", "stop", "length", "max_tokens", "tool_calls", "content_filter":
	default:
		return false
	}
	if call.ElapsedMS == nil {
		return false
	}
	for _, value := range []*int64{
		call.ElapsedMS, call.DeadlineMS, call.SystemBytes, call.InputBytes, call.OutputBytes,
		call.MaxOutputTokens, call.InputTokens, call.OutputTokens, call.ReasoningTokens,
	} {
		if value != nil && *value < 0 {
			return false
		}
	}
	return true
}

func verifiedTransportFailure(receipts []provider.GraphQualityTransportReceipt) bool {
	if len(receipts) == 0 {
		return false
	}
	for _, receipt := range receipts {
		if receipt.Status == http.StatusTooManyRequests || (receipt.Status == 0 && receipt.Failure == "pre_response_disconnect") {
			continue
		}
		return false
	}
	return true
}

func requestTurn(ctx context.Context, baseURL, thread, suffix string, body any) (store.Turn, error) {
	var turn struct{ Turn store.Turn }
	if err := requestJSON(ctx, http.MethodPost, baseURL+"/api/threads/"+thread+suffix, body, &turn); err != nil {
		return store.Turn{}, err
	}
	if turn.Turn.ID == "" {
		return store.Turn{}, errors.New("turn admission did not return a turn ID")
	}
	return turn.Turn, nil
}

func requestJSON(ctx context.Context, method, url string, body, reply any) error {
	var contents io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		contents = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, contents)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("graph evaluation HTTP request failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("graph evaluation HTTP status %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 20<<20)).Decode(reply)
}

func observe(ctx context.Context, st *store.Store, eng *engine.Engine, baseURL, threadID, turnID string, started time.Time, opt options, turns []string, row *observation) string {
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		turn, err := st.GetTurn(turnID)
		if err != nil {
			row.Reason = "turn receipt unavailable"
			return "infra_failure"
		}
		var snapshot json.RawMessage
		graphErr := requestJSON(ctx, http.MethodGet, baseURL+"/api/threads/"+threadID+"/graph?include_history=1", nil, &snapshot)
		if graphErr == nil {
			row.Graph = snapshot
			if row.FirstFact == nil && hasCitedFinding(snapshot) {
				ms := time.Since(started).Milliseconds()
				row.FirstFact = &ms
			}
		}
		live := eng.Status(threadID)
		if turn.Status != store.TurnRunning && !live.Running {
			if turn.Status == store.TurnDone && graphErr == nil {
				return "ok"
			}
			if graphErr != nil {
				row.Reason = "final committed graph unavailable"
				return "infra_failure"
			}
			row.Reason = "graph run ended in " + turn.Status + ": " + turn.Error
			row.FailureKind = "product_turn"
			row.possibleTransportFailure = true
			return "quality_failure"
		}
		if live.AwaitingContinue || live.AwaitingAnswer {
			row.Reason = "the run needed manual input to finish"
			row.FailureKind = "product_manual_input"
			return "quality_failure"
		}
		var usage observation
		if err := readGraphUsage(st, opt, turns, &usage); err != nil {
			row.Reason = err.Error()
			return "infra_failure"
		}
		if usage.Status == "quality_failure" {
			row.Reason = "turn reached shared model usage budget"
			row.FailureKind = "product_budget"
			return "quality_failure"
		}
		select {
		case <-ctx.Done():
			row.Reason = "turn reached shared time budget"
			row.FailureKind = "product_deadline"
			// A whole arm with only verified rejected requests may exhaust its
			// time waiting for upstream availability. A response that began
			// arriving makes the deadline a product observation instead.
			row.possibleTransportFailure = true
			return "quality_failure"
		case <-ticker.C:
		}
	}
}

func hasCitedFinding(snapshot json.RawMessage) bool {
	var graph struct {
		Links []struct {
			Rel      string          `json:"rel"`
			Status   string          `json:"status"`
			Evidence json.RawMessage `json:"evidence"`
		} `json:"links"`
	}
	if json.Unmarshal(snapshot, &graph) != nil {
		return false
	}
	for _, link := range graph.Links {
		if link.Status != "superseded" && link.Rel != "recorded_with" && link.Rel != "has_host" && link.Rel != "in_directory" &&
			len(link.Evidence) > len("[]") && !bytes.Equal(link.Evidence, []byte("null")) {
			return true
		}
	}
	return false
}

func readGraphUsage(st *store.Store, opt options, turns []string, row *observation) error {
	requests := provider.GraphQualityTransportReceipts()
	row.Usage.Requests = len(requests)
	durableFallback := len(requests) != 0
	for _, request := range requests {
		if request.Model != opt.model {
			return errors.New("wire request used a different provider model")
		}
		durableFallback = durableFallback && request.Status >= 200 && request.Status < 300
	}
	var input, output, completed int
	knownInput, knownOutput := true, true
	for _, id := range turns {
		calls, err := st.ListLLMCalls(id)
		if err != nil {
			return errors.New("model request receipts unavailable")
		}
		for _, call := range calls {
			completed++
			if call.ProviderID != opt.provider || call.Model != opt.model {
				return errors.New("run used a different provider or model")
			}
			knownInput = knownInput && call.PromptTokens > 0
			knownOutput = knownOutput && call.CompletionTokens > 0
			input = addGraphUsage(input, call.PromptTokens)
			output = addGraphUsage(output, call.CompletionTokens)
		}
	}
	wireInput, wireOutput := row.keepWireUsage(requests)
	if durableFallback && completed == len(requests) {
		if row.Usage.Input == nil && knownInput && input >= wireInput {
			row.Usage.Input = &input
		}
		if row.Usage.Output == nil && knownOutput && output >= wireOutput {
			row.Usage.Output = &output
		}
	}
	if row.exceedsUsageBudget(opt, wireInput, wireOutput) {
		row.Status, row.FailureKind, row.Reason = "quality_failure", "product_budget", "run exceeded shared model usage budget"
		row.possibleTransportFailure = false
	}
	return nil
}

func (row *observation) exceedsUsageBudget(opt options, input, output int) bool {
	if row.Usage.Input != nil {
		input = *row.Usage.Input
	}
	if row.Usage.Output != nil {
		output = *row.Usage.Output
	}
	return row.Usage.Requests > opt.maxRequests || input > opt.maxInput || output > opt.maxOutput
}

func addGraphUsage(total, value int) int {
	if value > math.MaxInt-total {
		return math.MaxInt
	}
	return total + value
}

// keepWireUsage gives complete observed wire totals precedence independently
// for input and output. Partial sums are lower bounds for budget enforcement.
func (row *observation) keepWireUsage(requests []provider.GraphQualityTransportReceipt) (int, int) {
	var input, output int
	knownInput, knownOutput := len(requests) != 0, len(requests) != 0
	for _, request := range requests {
		if request.InputTokens == nil {
			knownInput = false
		} else {
			input = addGraphUsage(input, *request.InputTokens)
		}
		if request.OutputTokens == nil {
			knownOutput = false
		} else {
			output = addGraphUsage(output, *request.OutputTokens)
		}
	}
	if knownInput {
		row.Usage.Input = &input
	}
	if knownOutput {
		row.Usage.Output = &output
	}
	return input, output
}

func seedTurn(st *store.Store, thread string, entry inputTurn, row *observation) error {
	turn := &store.Turn{ThreadID: thread, UserText: entry.UserText}
	if err := st.CreateTurn(turn); err != nil {
		return err
	}
	record := func(event store.Event) error {
		event.ThreadID, event.TurnID, event.AgentID = thread, turn.ID, swarm.DefaultManagerID
		return st.AppendEvent(&event)
	}
	if err := st.AppendMessages(thread, turn.ID, []store.Message{{Role: "user", Content: entry.UserText}, {Role: "assistant", Content: entry.Final}}); err != nil {
		return err
	}
	hasHuman, hasTerminal := false, false
	for _, event := range entry.Events {
		hasHuman = hasHuman || event.Kind == "user_message"
		hasTerminal = hasTerminal || event.Kind == "done" || event.Kind == "error"
	}
	if !hasHuman && entry.UserText != "" {
		if err := record(store.Event{Kind: "user_message", Text: entry.UserText}); err != nil {
			return err
		}
	}
	for _, source := range entry.Events {
		if source.Kind == "tool_result" && source.Call == "" {
			source.Call = source.ID
			if source.Tool == "" || source.Call == "" {
				return errors.New("a frozen tool result needs its tool and identity")
			}
			if err := record(store.Event{Kind: "tool_call", ToolCallID: source.Call, Text: source.Tool + "({})"}); err != nil {
				return err
			}
		}
		event := store.Event{ThreadID: thread, TurnID: turn.ID, AgentID: swarm.DefaultManagerID,
			Kind: source.Kind, Text: source.Text, ToolCallID: source.Call, Err: source.Err}
		if err := st.AppendEvent(&event); err != nil {
			return err
		}
		if source.ID != "" {
			recordEvidence(row, source.ID, event)
		}
	}
	status := entry.Status
	if status == "" {
		status = store.TurnDone
	}
	if !hasTerminal && entry.Final != "" {
		kind := "done"
		if status != store.TurnDone {
			kind = "error"
		}
		if err := record(store.Event{Kind: kind, Text: entry.Final}); err != nil {
			return err
		}
	}
	return st.FinishTurn(turn.ID, status, entry.Final, "")
}

var filenameInPrompt = regexp.MustCompile(`\b[a-zA-Z0-9_-]+\.txt\b`)

func installReadFixture(workspace string, entry inputTurn) error {
	filename := filenameInPrompt.FindString(entry.UserText)
	if filename == "" {
		return errors.New("ordinary case does not name its read fixture")
	}
	for _, event := range entry.Events {
		if event.Kind == "tool_result" && event.Tool == "read" {
			return os.WriteFile(filepath.Join(workspace, filename), []byte(event.Text), 0600)
		}
	}
	return errors.New("ordinary case is missing the frozen read result")
}

func locateOrdinaryEvidence(st *store.Store, turnID string, entry inputTurn, row *observation) error {
	events, err := st.ListTurnEvents(turnID)
	if err != nil {
		return errors.New("cannot locate ordinary tool evidence")
	}
	for _, source := range entry.Events {
		if source.Kind != "tool_result" || source.ID == "" {
			continue
		}
		for _, event := range events {
			if event.Kind == "tool_result" && !event.WorkRecordPayload && isFixtureRead(entry, source, event.Text) {
				recordEvidence(row, source.ID, event)
				break
			}
		}
	}
	return nil
}

func recordEvidence(row *observation, id string, event store.Event) {
	row.EventSequences[id], row.EventTexts[id] = event.Seq, event.Text
	row.EventIdentity[id] = map[string]string{"thread_id": event.ThreadID, "turn_id": event.TurnID}
}

func isFixtureRead(entry inputTurn, source inputEvent, text string) bool {
	header, body, ok := strings.Cut(text, "\n")
	name := filenameInPrompt.FindString(entry.UserText)
	if !ok || name == "" || source.Tool != "read" || !strings.Contains(header, " path="+name+" offset=") {
		return false
	}
	for _, line := range strings.Split(strings.TrimRight(source.Text, "\r\n"), "\n") {
		if line != "" && strings.Contains(body, "|"+strings.TrimSuffix(line, "\r")+"\n") {
			return true
		}
	}
	return false
}
