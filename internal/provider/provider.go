// Package provider turns configured endpoints into eino chat models. It owns
// one client per provider so a whole swarm shares a single connection pool,
// records per-call telemetry for tracing, and ships a scripted offline
// provider that lets the UI and its tests run with no endpoint at all.
package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/timing"
	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// CallRecord is a model request or a separate live observation for its trace.
type CallRecord struct {
	Backoff               *BackoffRecord
	GatewayTool           *GatewayToolLifecycle
	ModelAttemptRejection *ModelAttemptRejection
	AgentID               string
	WorkerGeneration      int
	ProviderID            string
	Model                 string
	InputMsgs             int
	InputChars            int
	OutputChars           int
	PromptTokens          int
	CompletionTokens      int
	TotalTokens           int
	CachedTokens          int
	ReasoningTokens       int
	FinishReason          string
	ResponseStatus        string
	ToolCallSignal        string
	RequestID             string
	Duration              time.Duration
	Err                   error
	BuiltinTools          []BuiltinToolEvent
}

// Recorder receives completed model requests and separate live observations.
// Implementations must be safe for concurrent use: a swarm calls several models
// at once. A Backoff observation must not be counted as a request or billed usage.
type Recorder func(CallRecord)

// Info describes one selectable model to the UI. A provider with a catalog
// of N names produces N rows so the composer can switch without a Settings
// row per name.
type Info struct {
	Capabilities  *SourceCapabilities `json:"capabilities,omitempty"`
	CatalogGroup  string              `json:"catalog_group,omitempty"`
	ID            string              `json:"id"`
	ProviderID    string              `json:"provider_id"`
	ProviderLabel string              `json:"provider_label"`
	Label         string              `json:"label"`
	Model         string              `json:"model"`
	Ready         bool                `json:"ready"`
	Default       bool                `json:"default"`
	// DefaultFollowsSetting is true when this default is a name the user set
	// (the account default, or a provider's configured model). A default that
	// is only the catalog's current first name is not one: remembering it on
	// the conversation keeps a later catalog refresh from changing the request.
	DefaultFollowsSetting bool `json:"default_follows_setting,omitempty"`
	// ContextWindow is this name's token limit, or 0 when nobody has said.
	ContextWindow    int       `json:"context_window"`
	ReasoningEfforts *[]string `json:"reasoning_efforts,omitempty"`
	// Source is SourceAccount for the signed-in server's models and
	// SourceProvider for the user's own endpoints.
	Source string `json:"source"`
}

// ChoiceID is the composer's selection key: provider plus model. A tab
// cannot appear in a provider id we generate, and is illegal in most model
// names; the UI treats it as opaque.
func ChoiceID(providerID, model string) string {
	return providerID + "\t" + model
}

// builder constructs the underlying model for one provider. It is swapped out
// by NewMockPool so the whole stack can run offline.
type builder func(ctx context.Context, p config.Provider) (model.BaseChatModel, error)

// Pool hands out chat models by provider id, caching one instance each.
//
// Caching matters beyond speed: a swarm can have a dozen agents talking to the
// same endpoint at once, and one shared client means one shared connection
// pool instead of a dozen.
type Pool struct {
	policyUse sync.RWMutex
	// Chat checks finish synchronously. A source save can wait for them
	// without waiting for an audio or other typed request's response.
	chatPolicyUse sync.RWMutex
	cfg           *config.Config
	build         builder
	mock          bool
	mockDelay     time.Duration
	// Fixed at construction, shared by every endpoint gate in this pool.
	backoffClock timing.Clock

	// account is the signed-in server's model catalog, nil when signed out.
	// Atomic because Resolve is reached from paths that already hold mu.
	account atomic.Pointer[AccountSource]
	// localAccounts holds extra server catalogs LOCAL can switch among.
	// Gateway mode does not list them. Signing out clears them.
	localAccounts   atomic.Pointer[localAccountList]
	catalogRevision atomic.Uint64

	capabilitiesRefresh func(context.Context) error
	capabilitiesTrigger func()
	mu                  sync.Mutex
	cache               map[string]model.BaseChatModel
	backoffs            map[string]*backoffGate
	requestBudgets      map[modelRequestBudgetKey]*modelRequestBudget
	// discover is swapped in tests so listing models does not need a network.
	discover func(ctx context.Context, p config.Provider) (Catalog, error)
}

// New returns a pool backed by real OpenAI-compatible endpoints.
func New(cfg *config.Config) *Pool {
	return NewWithBackoffClock(cfg, nil)
}

// NewWithBackoffClock injects only endpoint cooldown timing. A nil clock keeps
// real time; HTTP timeouts and request duration telemetry are unchanged.
func NewWithBackoffClock(cfg *config.Config, clock timing.Clock) *Pool {
	p := &Pool{cfg: cfg, cache: map[string]model.BaseChatModel{}, backoffClock: timing.OrReal(clock)}
	p.build = func(ctx context.Context, prov config.Provider) (model.BaseChatModel, error) {
		prov = p.cfg.ModelTimeoutsSnapshot().Apply(prov)
		return buildOpenAIWithRequestBudget(ctx, prov, p.requestBudgetLocked(prov))
	}
	return p
}

// NewMock returns a pool whose models are scripted: no network, deterministic
// output, and a full manager/worker swarm exercise. This is what `--mock`
// runs on and what the end-to-end tests drive.
func NewMock(cfg *config.Config) *Pool {
	return NewMockWithStreamDelay(cfg, mockStreamDelay(testing.Testing()))
}

// NewMockWithStreamDelay preserves a fixture's explicit per-chunk pacing across
// every role. Use it when exercising stream coalescing or actions during a turn.
func NewMockWithStreamDelay(cfg *config.Config, delay time.Duration) *Pool {
	return &Pool{
		cfg: cfg,
		build: func(context.Context, config.Provider) (model.BaseChatModel, error) {
			return newMockModelWithStreamDelay("", delay), nil
		},
		mock:      true,
		mockDelay: delay,
		cache:     map[string]model.BaseChatModel{},
	}
}

// IsMock reports whether this pool is the scripted offline one, which the UI
// surfaces so nobody mistakes a demo answer for a real one.
func (p *Pool) IsMock() bool { return p.mock }

// ErrUnknownProvider identifies a removed provider without parsing error prose.
var ErrUnknownProvider = errors.New("provider: unknown provider")

// ErrNoConversationModel reports that there is no default route for a new conversation.
var ErrNoConversationModel = errors.New("no conversation model available; enable a provider or sign in to an account with chat models")

// Resolve returns the provider record for id, falling back to the configured
// default when id is empty.
func (p *Pool) Resolve(id string) (config.Provider, error) {
	if strings.TrimSpace(id) == "" {
		id = p.DefaultProviderID()
		if id == "" {
			return config.Provider{}, ErrNoConversationModel
		}
	}
	if src := p.accountForExecution(id); src != nil {
		if src.unavailable {
			return config.Provider{}, ErrAccountModelsUnavailable
		}
		preferred := ""
		if !p.localExecution() {
			preferred = p.accountModel()
		}
		return src.provider(preferred), nil
	}
	if strings.HasPrefix(id, config.AccountSourcePrefix) {
		return config.Provider{}, ErrAccountLoginRequired
	}
	prov, ok := p.cfg.Provider(id)
	if !ok {
		return config.Provider{}, fmt.Errorf("%w %q", ErrUnknownProvider, id)
	}
	if p.mock {
		// Offline runs are usually against an unconfigured provider, and a
		// turn recorded with a blank model name is unreadable in a trace.
		// The label is overwritten too: nothing here reaches the configured
		// endpoint, so naming it after that endpoint would be a lie. A
		// conversation that already picked a catalog name keeps it, so the
		// composer switch is what the trace shows.
		if strings.TrimSpace(prov.Model) == "" {
			prov.Model = MockModelName
		}
		prov.Label = "Offline (scripted)"
	}
	return prov, nil
}

// ResolveModel is Resolve plus a per-conversation override. Empty model
// means the provider's configured default (and, offline, MockModelName).
func (p *Pool) ResolveModel(id, model string) (config.Provider, error) {
	if p.OfficialOnly() {
		src := p.activeAccount()
		if src.unavailable {
			return config.Provider{}, ErrAccountModelsUnavailable
		}
		if id == src.id && model != "" {
			if !src.permits(model) {
				return config.Provider{}, ErrModelPolicy
			}
			prov := src.provider("")
			prov.Model = model
			return prov, nil
		}
		return src.provider(""), nil
	}
	if strings.TrimSpace(model) == "" {
		if ref, ok := p.ModelPolicy().Bindings["conversation"]; ok && (strings.TrimSpace(id) == "" || id == ref.ProviderID) {
			id, model = ref.ProviderID, ref.Model
		}
	}
	prov, err := p.Resolve(id)
	if err != nil {
		return config.Provider{}, err
	}
	if src := p.accountForExecution(prov.ID); src != nil && src.profiled {
		prov.Model = config.OfficialModelAlias
		return prov, nil
	}
	if m := strings.TrimSpace(model); m != "" {
		prov.Model = m
	}
	return prov, nil
}

// WindowFor is the token limit the composer meter uses for this selection.
// The scripted provider invents MockContextWindow when nothing is configured,
// so --mock still has a ring; a real endpoint stays at 0 until Settings or
// Discover fills one in.
func (p *Pool) WindowFor(id, model string) int {
	prov, err := p.ResolveModel(id, model)
	if err != nil {
		if p.mock {
			return MockContextWindow
		}
		return 0
	}
	if n := prov.WindowFor(model); n > 0 {
		return n
	}
	if p.mock {
		return MockContextWindow
	}
	return 0
}

// MockModelName is what the scripted provider reports as its model, so a
// stored turn always says what produced it.
const MockModelName = "mock"

// MockContextWindow is the scripted provider's simulated limit. Real
// endpoints never inherit it: it exists so --mock still has a ring to show.
const MockContextWindow = 128000

// List describes every selectable model for the composer. One provider with
// a catalog of three names is three rows, grouped by provider_id in the UI.
// An endpoint switched off in Settings is omitted. Lookup still resolves it,
// so a conversation that already picked it keeps running.
func (p *Pool) List() []Info {
	if p.localExecution() {
		return p.listLocalModels()
	}
	var rows []Info
	if !p.OfficialOnly() {
		rows = listModels(p.cfg.Snapshot(), p.mock)
	}
	var accountRows []Info
	if src := p.activeAccount(); src != nil && !src.unavailable {
		isDefault := p.DefaultProviderID() == src.ID()
		if isDefault {
			for i := range rows {
				rows[i].Default = false
				rows[i].DefaultFollowsSetting = false
			}
		}
		accountRows = src.rows(isDefault, p.accountModel())
	}
	return p.markConversationBinding(append(accountRows, rows...))
}

// A scoped conversation model can differ from the provider's own configured
// model. Mark its exact row so the PC and paired phone display that choice.
func (p *Pool) markConversationBinding(rows []Info) []Info {
	ref, ok := p.ModelPolicy().Bindings["conversation"]
	if !ok {
		return rows
	}
	found := false
	for i := range rows {
		if rows[i].ProviderID != ref.ProviderID {
			continue
		}
		selected := rows[i].Model == ref.Model
		found = found || selected
		rows[i].Default, rows[i].DefaultFollowsSetting = selected, selected
	}
	if !found {
		for _, row := range rows {
			if row.ProviderID == ref.ProviderID {
				row.ID, row.Label, row.Model = ChoiceID(ref.ProviderID, ref.Model), ref.Model, ref.Model
				row.Default, row.DefaultFollowsSetting, row.Ready = true, true, false
				row.ContextWindow = p.WindowFor(ref.ProviderID, ref.Model)
				row.ReasoningEfforts = nil
				return append(rows, row)
			}
		}
	}
	return rows
}

func (p *Pool) accountModel() string {
	if p == nil || p.cfg == nil {
		return ""
	}
	if src := p.activeAccount(); src != nil && (src.managed || src.negotiated && src.capabilities != nil && !src.capabilities.Capabilities["conversation"].Configurable) {
		return src.defaults["conversation"]
	}
	m := p.cfg.ModelsSnapshot()
	if ref, ok := p.ModelPolicy().Bindings["conversation"]; ok {
		if src := p.activeAccount(); src != nil && ref.ProviderID == src.id {
			return ref.Model
		}
	}
	if name := strings.TrimSpace(m.AccountModel); name != "" {
		return name
	}
	if src := p.activeAccount(); src != nil {
		return src.defaults["conversation"]
	}
	return ""
}

func listModels(cfg *config.Config, mock bool) []Info {
	p := &Pool{cfg: cfg, mock: mock}
	out := make([]Info, 0, len(p.cfg.Models.Providers))
	for _, prov := range p.cfg.Models.Providers {
		if !prov.Listed() {
			continue
		}
		if resolved, err := p.Resolve(prov.ID); err == nil {
			prov = resolved
		}
		names := prov.Models()
		if len(names) == 0 && p.mock {
			names = []string{MockModelName}
		}
		ready := p.mock || prov.EndpointReady()
		label := prov.GroupName()
		for _, name := range names {
			isDefault := name == prov.Model || (prov.Model == "" && p.mock && name == MockModelName)
			out = append(out, Info{
				ID:                    ChoiceID(prov.ID, name),
				ProviderID:            prov.ID,
				ProviderLabel:         label,
				Label:                 name,
				Model:                 name,
				Ready:                 ready && name != "",
				Default:               isDefault,
				DefaultFollowsSetting: isDefault,
				ContextWindow:         p.WindowFor(prov.ID, name),
				ReasoningEfforts:      publishedReasoningEfforts(prov.ModelReasoningEfforts[name]),
				Source:                SourceProvider,
			})
		}
	}
	return out
}

func cacheKey(id, model string) string {
	return id + "\x00" + strings.TrimSpace(model)
}

// Get returns the shared chat model for a provider id and model name.
func (p *Pool) Get(ctx context.Context, id, model string) (model.BaseChatModel, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prov, err := p.ResolveModel(id, model)
	if err != nil {
		return nil, err
	}
	key := cacheKey(prov.ID, prov.Model)
	if m, ok := p.cache[key]; ok {
		return m, nil
	}
	m, err := p.build(ctx, prov)
	if err != nil {
		return nil, err
	}
	m = p.trackedModel(m, prov)
	p.cache[key] = m
	return m, nil
}

// Invalidate drops cached clients. Settings changes call it so the next turn
// picks up the new endpoint without a restart.
func (p *Pool) Invalidate() {
	p.mu.Lock()
	p.cache = map[string]model.BaseChatModel{}
	p.requestBudgets = nil
	p.catalogRevision.Add(1)
	p.mu.Unlock()
}

// CatalogRevision changes when a published account or settings update
// invalidates the pool. Clients can reload the catalog without probing models.
func (p *Pool) CatalogRevision() uint64 { return p.catalogRevision.Load() }

// ModelBuilder returns the per-agent model factory the swarm registry needs.
// Every agent in a run shares the provider's client for a given model name
// and gets its own telemetry-recording wrapper so a trace can attribute each
// call to an agent. effort is the conversation's thinking level, applied to
// every model call as an option so the shared client stays cached. Empty effort
// inherits the configured default. An empty default sends nothing. model
// overrides the provider's configured default.
//
// The mock provider is the exception: it scripts each role differently, so it
// builds a fresh model per agent.
func (p *Pool) ModelBuilder(ctx context.Context, id, modelName, effort string, rec Recorder) (func(role, agentID string) model.BaseChatModel, error) {
	return p.modelBuilder(ctx, id, modelName, p.effectiveReasoningEffort(effort), false, rec)
}

// ConversationModelBuilder checks the current catalog for the selected
// conversation model before constructing its per-agent factory.
func (p *Pool) ConversationModelBuilder(ctx context.Context, id, modelName, effort string, rec Recorder) (func(string, string) model.BaseChatModel, error) {
	return p.modelBuilder(ctx, id, modelName, effort, true, rec)
}

func (p *Pool) effectiveReasoningEffort(effort string) string {
	if normalized := config.NormalizeReasoning(effort); normalized != "" {
		return normalized
	}
	return config.NormalizeReasoning(p.cfg.SwarmSnapshot().DefaultReasoningEffort)
}

// When checkConversationEffort is false, the caller has already selected the
// effective effort. Restored worker bindings keep their recorded value.
func (p *Pool) modelBuilder(ctx context.Context, id, modelName, effort string, checkConversationEffort bool, rec Recorder) (func(role, agentID string) model.BaseChatModel, error) {
	prov, err := p.ResolveModel(id, modelName)
	if err != nil {
		return nil, err
	}
	if source := p.accountForExecution(prov.ID); source != nil && source.discoveryInterrupted && ctx.Value(recoverChatDiscoveryKey{}) == true {
		prov, err = p.recoverChatSelection(ctx, prov, source, id, modelName)
		if err != nil {
			return nil, err
		}
	}
	if checkConversationEffort {
		effort, err = p.modelReasoningEffort(prov, effort)
		if err != nil {
			return nil, err
		}
	}
	limit := p.cfg.SwarmSnapshot().CompletionTokenLimit()
	if p.mock {
		return func(role, agentID string) model.BaseChatModel {
			script := mockGraphFiles(prov.Model)
			if script != nil && role == managerRole {
				picked := &mockModel{script: script, role: role, chunkDelay: p.mockDelay}
				return wrap(p.trackedModel(picked, prov), agentID, prov, effort, limit, rec)
			}
			return wrap(p.trackedModel(newMockModelWithStreamDelay(role, p.mockDelay), prov), agentID, prov, effort, limit, rec)
		}, nil
	}
	if !prov.Ready() {
		return nil, fmt.Errorf("provider: %q has no base_url or model configured; open Settings and finish setting it up", prov.ID)
	}

	var shared model.BaseChatModel
	role, _ := ctx.Value(capabilityRoleKey{}).(string)
	if source := p.accountForExecution(prov.ID); source != nil && source.negotiated && role != "" && source.chatAPI(role) != prov.APIMode {
		prov.APIMode = source.chatAPI(role)
		shared, err = p.build(ctx, prov)
		if err == nil {
			shared = p.trackedModel(shared, prov)
		}
	} else {
		shared, err = p.Get(ctx, prov.ID, prov.Model)
	}
	if err != nil {
		return nil, err
	}
	return func(role, agentID string) model.BaseChatModel {
		return wrap(p.guardCapability(shared, prov.ID, role), agentID, prov, effort, limit, rec)
	}, nil
}

func buildOpenAI(ctx context.Context, p config.Provider) (model.BaseChatModel, error) {
	return buildOpenAIWithRequestBudget(ctx, p, nil)
}

func buildOpenAIWithRequestBudget(ctx context.Context, p config.Provider, budget *modelRequestBudget) (model.BaseChatModel, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if !p.Ready() {
		return nil, fmt.Errorf("provider: %q needs a base_url and a model", p.ID)
	}
	client := chatHTTPClientWithRequestBudget(p.Timeout(), p.FirstByteTimeout(), budget)
	if p.APIMode == "responses" {
		return newResponsesModelWithClient(p, client)
	}
	// HTTPClient, not Timeout: eino puts Timeout on http.Client, which
	// includes the streamed body and kills a long thought mid-token.
	m, err := openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
		BaseURL:    strings.TrimSpace(p.BaseURL),
		APIKey:     strings.TrimSpace(p.APIKey),
		Model:      strings.TrimSpace(p.Model),
		HTTPClient: client,
	})
	if err != nil {
		return nil, fmt.Errorf("provider: build %q: %w", p.ID, err)
	}
	// eino-ext copies Message.Content onto ChatCompletionMessage even when
	// UserInputMultiContent is set; go-openai then refuses to marshal.
	return &exclusiveContentModel{inner: m}, nil
}

// ---------- telemetry ----------

// wrap returns m instrumented to report every call to rec, to carry the
// conversation's thinking level, and to send max_tokens. A model with no
// recorder, no effort and no output cap is returned untouched.
func wrap(m model.BaseChatModel, agentID string, p config.Provider, effort string, maxTokens int, rec Recorder) model.BaseChatModel {
	if rec == nil && effort == "" && maxTokens <= 0 {
		return m
	}
	r := &recordingModel{inner: m, agentID: agentID, providerID: p.ID, model: p.Model, baseURL: p.BaseURL, reasoning: effort, maxTokens: maxTokens, rec: rec}
	if shared, ok := m.(*recordingModel); ok && (shared.gate != nil || shared.policyUse != nil) && shared.rec == nil {
		// Admission and telemetry must surround the same request. Wrapping the
		// gate again would count a cancelled wait as a completed model call.
		r.inner, r.gate, r.policyUse = shared.inner, shared.gate, shared.policyUse
		r.onResult, r.roleSource, r.refreshPolicy = shared.onResult, shared.roleSource, shared.refreshPolicy
		r.gatewayToolEvents = shared.gatewayToolEvents
	}
	return r
}

// recordingModel times each request and reports its shape. It deliberately
// records sizes rather than prompts: enough to explain a slow or failed turn
// without copying whole conversations into the database. It also injects the
// conversation's reasoning effort as a per-call option, which keeps the shared
// client cached instead of one instance per thinking level.
type recordingModel struct {
	policyUse         func() (func(), error)
	roleSource        func() *AccountSource
	gatewayToolEvents func() bool
	onResult          func(error)
	inner             model.BaseChatModel
	gate              *backoffGate
	agentID           string
	providerID        string
	model             string
	baseURL           string
	reasoning         string

	// Account chat can refresh a suspended grant before this request.
	refreshPolicy func(context.Context) error
	apiMode       string
	// optionalEffort marks reasoning as an engine default for a background
	// call, not a level the human chose: an endpoint that rejects it is asked
	// again without it.
	optionalEffort bool
	firstReasoning *firstRequestReasoning
	maxTokens      int
	rec            Recorder
}

// withReasoning prepends the reasoning-effort option when one is set. It goes
// first so an explicit caller option later in the list still wins.
func (r *recordingModel) withReasoning(opts []model.Option, level string) []model.Option {
	if r.maxTokens > 0 {
		opts = append([]model.Option{model.WithMaxTokens(r.maxTokens)}, opts...)
	}
	if level == "" {
		return opts
	}
	return append([]model.Option{r.reasoningOption(level)}, opts...)
}

func (r *recordingModel) reasoningOption(level string) model.Option {
	if _, ok := r.inner.(*responsesModel); ok {
		return responsesReasoningOption(level)
	}
	if level == config.ReasoningNone {
		if _, ok := r.inner.(*mockModel); ok {
			return model.WrapImplSpecificOptFn(func(o *mockOptions) { o.thinkingOff = true })
		}
		return openaimodel.WithExtraFields(config.ChatThinkingOffFields(r.baseURL))
	}
	return openaimodel.WithReasoningEffort(openaimodel.ReasoningEffortLevel(level))
}

func (r *recordingModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	out, err := r.generate(ctx, in, r.withReasoning(opts, r.reasoning))
	if !singleGenerateDeadline(ctx) && r.effortRejected(ctx, err) {
		out, err = r.withoutReasoningEffort().generate(ctx, in, r.withReasoning(opts, ""))
	}
	return out, err
}

func (r *recordingModel) generateOnce(ctx context.Context, in []*schema.Message, opts []model.Option) (*schema.Message, error) {
	ctx, finish, err := r.admit(ctx)
	if err != nil {
		return nil, modelCallError(err)
	}
	recorder := r.requestRecorder(ctx)
	ctx, outcome := observeCallOutcome(ctx, recorder != nil)
	ctx = r.observeResponsesRejections(ctx, recorder)
	ctx, builtin := observeBuiltinTools(ctx, recorder != nil)
	ctx, route := observeRouteRejection(ctx, r.roleSource != nil)
	start := time.Now()
	opts, thinkingOff := r.firstRequestOptions(opts)
	out, err := r.inner.Generate(ctx, in, opts...)
	outcome.message(out)
	err = r.recordGatewayLoggingRefusal(ctx, route, recorder, err)
	err = route.wrap(err)
	if err == nil && thinkingOff && reportedThinking(out) {
		err = errThinkingOffIgnored
	}
	finish(err)
	if recorder != nil {
		rec := r.base(ctx, in, start)
		rec.BuiltinTools = builtin.snapshot()
		rec.Err = err
		if out != nil {
			rec.OutputChars = len(out.Content) + len(out.ReasoningContent)
			applyUsage(&rec, tokenUsageOf(out))
		}
		recorder(rec)
	}
	if err == errThinkingOffIgnored {
		return nil, modelCallError(err)
	}
	return out, modelCallError(err)
}

func (r *recordingModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	ctx = withoutSingleGenerateDeadline(ctx)
	out, err := r.stream(ctx, in, r.withReasoning(opts, r.reasoning))
	if r.effortRejected(ctx, err) {
		out, err = r.withoutReasoningEffort().stream(ctx, in, r.withReasoning(opts, ""))
	}
	return out, err
}

func (r *recordingModel) streamOnce(ctx context.Context, in []*schema.Message, opts []model.Option) (*schema.StreamReader[*schema.Message], error) {
	completion := &streamCompletion{}
	ctx = context.WithValue(ctx, streamCompletionKey{}, completion)
	ctx, finish, err := r.admit(ctx)
	if err != nil {
		return nil, modelCallError(err)
	}
	recorder := r.requestRecorder(ctx)
	ctx, outcome := observeCallOutcome(ctx, recorder != nil)
	ctx = r.observeResponsesRejections(ctx, recorder)
	ctx, route := observeRouteRejection(ctx, r.roleSource != nil)
	progress, _ := ctx.Value(backoffProgressKey{}).(func())
	if recorder != nil && r.agentID == swarm.DefaultManagerID && r.gatewayToolEvents != nil && r.gatewayToolEvents() {
		ctx = context.WithValue(ctx, gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
			recorder(CallRecord{AgentID: r.agentID, GatewayTool: &event})
		})
	}
	retryWorker := r.canRetryWorkerStream(ctx)
	ctx, builtin := observeBuiltinTools(ctx, recorder != nil || retryWorker)
	start := time.Now()
	opts, thinkingOff := r.firstRequestOptions(opts)
	stream, err := r.inner.Stream(ctx, in, opts...)
	err = r.recordGatewayLoggingRefusal(ctx, route, recorder, err)
	err = route.wrap(err)
	if err != nil {
		finish(err)
	}
	if recorder == nil && ((!retryWorker && !thinkingOff && r.gate == nil && r.policyUse == nil) || err != nil) {
		return stream, modelCallError(err)
	}
	if err != nil {
		rec := r.base(ctx, in, start)
		rec.BuiltinTools = builtin.snapshot()
		rec.Err = completion.traceError(ctx, err)
		recorder(rec)
		return nil, modelCallError(err)
	}
	// A streamed call is not over when Stream returns, it is over when the
	// stream is drained — so relay it and emit the record at the end, where
	// both the real duration and the output size are known. The pipe stops
	// relaying when its reader closes. A caller abandoning a silent upstream
	// must also cancel ctx to interrupt the SDK's pending Recv.
	sr, sw := schema.Pipe[*schema.Message](streamRelayBuffer)
	go func() {
		defer stream.Close()
		defer sw.Close()
		defer finish(context.Canceled)
		chars := 0
		var usage *schema.TokenUsage
		finished := false
		for {
			msg, recvErr := stream.Recv()
			outcome.message(msg)
			if recvErr == nil && thinkingOff && reportedThinking(msg) {
				usage = mergeUsage(usage, msg)
				recvErr = errThinkingOffIgnored
			}
			if isStreamEnd(recvErr) && completion.http.Load() && !completion.done.Load() && !finished {
				recvErr = io.ErrUnexpectedEOF
			}
			if recvErr != nil {
				recvErr = r.recordGatewayLoggingRefusal(ctx, route, recorder, recvErr)
				if isStreamEnd(recvErr) {
					finish(nil)
				} else {
					finish(recvErr)
				}
				rec := r.base(ctx, in, start)
				rec.BuiltinTools = builtin.snapshot()
				rec.OutputChars = chars
				applyUsage(&rec, usage)
				if !isStreamEnd(recvErr) {
					rec.Err = completion.traceError(ctx, recvErr)
				}
				// The consumer may shut down storage after this terminal result.
				// Finish recording the call before allowing that shutdown to race it.
				if recorder != nil {
					recorder(rec)
				}
				if rec.Err != nil {
					if retryWorker && ctx.Err() == nil && !finished && !completion.done.Load() && len(rec.BuiltinTools) == 0 {
						recvErr = grantWorkerStreamReset(recvErr)
					}
					sw.Send(nil, modelCallError(recvErr))
				}
				return
			}
			if msg != nil {
				if progress != nil && hasRecoveryContent(msg) {
					progress()
				}
				if msg.ResponseMeta != nil && msg.ResponseMeta.FinishReason != "" {
					finished = true
				}
				chars += len(msg.Content) + len(msg.ReasoningContent)
				usage = mergeUsage(usage, msg)
			}
			if closed := sw.Send(msg, nil); closed {
				rec := r.base(ctx, in, start)
				rec.BuiltinTools = builtin.snapshot()
				rec.OutputChars = chars
				applyUsage(&rec, usage)
				if recorder != nil {
					recorder(rec)
				}
				return
			}
		}
	}()
	return sr, nil
}

// streamRelayBuffer keeps the relay from serializing the provider's stream
// behind the consumer's rendering work.
const streamRelayBuffer = 16

func isStreamEnd(err error) bool {
	return errors.Is(err, io.EOF)
}

func (r *recordingModel) base(ctx context.Context, in []*schema.Message, start time.Time) CallRecord {
	chars := 0
	for _, m := range in {
		if m != nil {
			chars += len(m.Content)
		}
	}

	rec := CallRecord{
		AgentID:          r.agentID,
		WorkerGeneration: r.workerGeneration(ctx),
		ProviderID:       r.providerID,
		Model:            r.model,
		InputMsgs:        len(in),
		InputChars:       chars,
		Duration:         time.Since(start),
	}
	outcomeFor(ctx).apply(&rec)
	return rec
}

func (r *recordingModel) workerGeneration(ctx context.Context) int {
	if identity, ok := swarm.ToolCaller(ctx); ok && identity.AgentID == r.agentID && identity.Generation > 0 {
		return identity.Generation
	}
	return 0
}

func tokenUsageOf(msg *schema.Message) *schema.TokenUsage {
	if msg == nil || msg.ResponseMeta == nil {
		return nil
	}
	return msg.ResponseMeta.Usage
}

func mergeUsage(cur *schema.TokenUsage, msg *schema.Message) *schema.TokenUsage {
	next := tokenUsageOf(msg)
	if next == nil || (next.PromptTokens == 0 && next.CompletionTokens == 0 && next.TotalTokens == 0) {
		return cur
	}
	return next
}

func applyUsage(rec *CallRecord, u *schema.TokenUsage) {
	if rec == nil || u == nil {
		return
	}
	rec.PromptTokens = u.PromptTokens
	rec.CompletionTokens = u.CompletionTokens
	rec.TotalTokens = u.TotalTokens
	rec.CachedTokens = u.PromptTokenDetails.CachedTokens
	rec.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	if rec.TotalTokens == 0 {
		rec.TotalTokens = rec.PromptTokens + rec.CompletionTokens
	}
}
