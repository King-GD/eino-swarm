// Package config is zwai's on-disk configuration: one YAML file under the
// data directory, loaded at startup and rewritten whenever the UI saves
// settings. Nothing in the codebase hardcodes an endpoint or a model name —
// everything a deployment needs to change lives here.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// EnvDataDir overrides the default data directory.
const EnvDataDir = "ZWAI_HOME"

// FileName is the config file's name inside the data directory.
const FileName = "config.yaml"

// Config is the whole configuration tree.
type Config struct {
	mu *sync.RWMutex

	Server      ServerConfig      `yaml:"server" json:"server"`
	Models      ModelsConfig      `yaml:"models" json:"models"`
	Swarm       SwarmConfig       `yaml:"swarm" json:"swarm"`
	Tools       ToolsConfig       `yaml:"tools" json:"tools"`
	MCP         MCPConfig         `yaml:"mcp" json:"-"`
	Memory      MemoryConfig      `yaml:"memory" json:"memory"`
	Personality PersonalityConfig `yaml:"personality" json:"personality"`
	Log         LogConfig         `yaml:"log" json:"log"`
	UI          UIConfig          `yaml:"ui" json:"ui"`
	Remote      RemoteConfig      `yaml:"remote" json:"remote"`
	Search      SearchConfig      `yaml:"search" json:"search"`
	Speech      SpeechConfig      `yaml:"speech" json:"speech"`
	TaskPanels  TaskPanelConfig   `yaml:"task_panels" json:"task_panels"`
	Clients     ClientsConfig     `yaml:"clients" json:"clients"`
	// ModelTimeouts holds installation-wide chat transport preferences.
	ModelTimeouts ModelTimeoutConfig `yaml:"model_timeouts,omitempty" json:"model_timeouts"`
	// Product is omitted while the install stays on the default FOFA behavior.
	Product ProductConfig `yaml:"product,omitempty" json:"product,omitempty"`

	// dataDir is where this config was loaded from. Not serialized: the file
	// cannot meaningfully record its own location.
	dataDir string `yaml:"-"`
	// repairs lists values this version cleared while loading. Not stored.
	repairs []ConfigRepair `yaml:"-" json:"-"`
}

// ServerConfig covers the HTTP surface both UIs are served from.
type ServerConfig struct {
	// Addr is the listen address for `zwai web`. Desktop mode always binds a
	// random loopback port instead.
	Addr string `yaml:"addr" json:"addr"`
	// OpenBrowser opens the default browser when `zwai web` starts.
	OpenBrowser bool `yaml:"open_browser" json:"open_browser"`
}

// ModelsConfig is the provider list plus which one new conversations use.
type ModelsConfig struct {
	Bindings map[string]map[string]ModelRef `yaml:"bindings,omitempty" json:"bindings,omitempty"`
	Default  string                         `yaml:"default" json:"default"`
	// DefaultSource is account or provider: whose models a new conversation
	// starts on when both are available. See settleDefaultSource.
	DefaultSource string `yaml:"default_source" json:"default_source"`
	// AccountModel is the conversation model a new chat uses on the server
	// account. Empty keeps the first conversational name. It is a name, not
	// the gateway: provider id, and it is ignored when that name is no longer
	// a conversation model. A published official profile does not send it.
	AccountModel string `yaml:"account_model,omitempty" json:"account_model,omitempty"`
	// AccountPresentation is official or full. Official hides the model list
	// while an account profile is published. Absent means official and is not
	// written back over an older file until a save sets it.
	AccountPresentation string     `yaml:"account_presentation,omitempty" json:"account_presentation,omitempty"`
	Providers           []Provider `yaml:"providers" json:"providers"`
}

// SwarmConfig bounds the agent swarm.
type SwarmConfig struct {
	MaxConcurrent        int `yaml:"max_concurrent" json:"max_concurrent"`
	AgentTimeoutSeconds  int `yaml:"agent_timeout_seconds" json:"agent_timeout_seconds"`
	MaxTurns             int `yaml:"max_turns" json:"max_turns"`
	ManagerMaxIterations int `yaml:"manager_max_iterations" json:"manager_max_iterations"`
	// ProgressIntervalSeconds is how often a running turn emits a progress
	// pulse. It is the only thing that moves on screen while every agent is
	// busy inside a long tool call, so it is a comfort setting, not a limit.
	ProgressIntervalSeconds int `yaml:"progress_interval_seconds" json:"progress_interval_seconds"`
	// DeltaCoalesceMS is how long streamed tokens wait to be sent as one
	// event. A token every few milliseconds would redraw the whole UI; one
	// pulse per interval keeps the screen moving without a frame per token.
	DeltaCoalesceMS int `yaml:"delta_coalesce_ms" json:"delta_coalesce_ms"`
	// AutoTitle asks the model for a short sidebar name after the first
	// finished turn, and for an inbox label when a wait is created without
	// a title. Off leaves the truncated first message / prompt. A name the
	// user typed is never overwritten either way.
	AutoTitle bool `yaml:"auto_title" json:"auto_title"`
	// ComposerPredictions asks for one next
	// message after a visible reply, and the PC composer shows it as the
	// empty input's placeholder. Tab inserts it; Enter sends it. Off stops
	// the extra call. An older file without the key stays on.
	ComposerPredictions bool `yaml:"composer_predictions" json:"composer_predictions"`
	// Graph mounts the graph tools and the Work-record panel's graph. The
	// older work_ledger and knowledge keys are ignored.
	Graph bool `yaml:"graph" json:"graph"`
	// SelectionTranslation enables the on-demand translation action.
	SelectionTranslation bool `yaml:"selection_translation" json:"selection_translation"`
	// IncrementalExecution adds implementation-first and requirement-based
	// verification guidance to ordinary manager turns. It is opt-in.
	IncrementalExecution bool `yaml:"incremental_execution" json:"incremental_execution"`
	// DefaultReasoningEffort fills an unspecified model-call effort. Empty
	// preserves existing call defaults. An explicit call effort takes priority.
	DefaultReasoningEffort string `yaml:"default_reasoning_effort" json:"default_reasoning_effort"`
	// TitleProvider and TitleModel pin which endpoint names conversations
	// and untitled waits. Both empty follows the conversation's (or the
	// wait's) own model so a cheap namer is opt-in. A provider with an
	// empty model name uses that provider's configured default.
	TitleProvider string `yaml:"title_provider" json:"title_provider"`
	TitleModel    string `yaml:"title_model" json:"title_model"`
	// CompactProvider and CompactModel pin which endpoint folds older replay.
	// Same empty-means-follow-the-conversation rule as the namer.
	CompactProvider string `yaml:"compact_provider" json:"compact_provider"`
	CompactModel    string `yaml:"compact_model" json:"compact_model"`
	// ContextCharBudget is how many runes of replay+goal+briefing count as
	// "full" for the /compact hint. Zero or negative is repaired to the default
	// so the percentage cannot silently vanish.
	ContextCharBudget int `yaml:"context_char_budget" json:"context_char_budget"`
	// CompactKeepMessages is how many recent user/assistant replay messages
	// stay verbatim when the human runs /compact. The rest become the briefing.
	CompactKeepMessages int `yaml:"compact_keep_messages" json:"compact_keep_messages"`
	// AutoCompactTokens is how many prompt tokens may sit on a manager call
	// before the next one is rewritten: older messages become a briefing,
	// the recent tail stays. Zero or negative is repaired to the default so
	// a long ReAct loop cannot silently skip compression. The same pin as
	// /compact (compact_provider / compact_model) does the summary.
	AutoCompactTokens int `yaml:"auto_compact_tokens" json:"auto_compact_tokens"`
	// GoalMaxAutoTurns is how many consecutive engine-started turns may
	// pursue an open standing objective without another human message.
	// Zero or negative is repaired to the default so a hand-edit cannot
	// leave a goal looping forever or refusing to continue at all.
	GoalMaxAutoTurns int `yaml:"goal_max_auto_turns" json:"goal_max_auto_turns"`
	// GoalSessionMaxIterations is the manager ReAct slice while a /goal
	// is open. Hitting it extends the same turn (no confirm, no
	// auto-continue spent). Zero or negative is repaired to the default.
	GoalSessionMaxIterations int `yaml:"goal_session_max_iterations" json:"goal_session_max_iterations"`
	// GoalAutoCompactPercent is how full a confirmed context window must be
	// (0-100) before compression runs, in-turn and before a goal
	// auto-continue. Zero or negative is repaired to the default; above
	// 100 is clamped. An unknown window ignores this and uses
	// AutoCompactTokens.
	GoalAutoCompactPercent int `yaml:"goal_auto_compact_percent" json:"goal_auto_compact_percent"`
	// CompactOutputReserveTokens is how many tokens of a confirmed window
	// stay free for the completion. The trigger is the lesser of the
	// percent and window−max(reserve, max_completion_tokens). The
	// completion cap counts because the request sends it as max_tokens.
	// Zero or negative is repaired to the default. A window smaller than
	// that headroom uses the percent alone.
	CompactOutputReserveTokens int `yaml:"compact_output_reserve" json:"compact_output_reserve"`
	// MaxCompletionTokens is max_tokens on Chat Completions requests and
	// max_output_tokens on Responses requests. Omitting it
	// lets the endpoint pick a small default, and a thinking model can
	// spend that entire default before it emits an answer or a tool call.
	// Zero or negative is repaired to the default.
	MaxCompletionTokens int `yaml:"max_completion_tokens" json:"max_completion_tokens"`
	// RecoverReasoningOutputLimit permits one durable same-turn recovery when
	// a manager generation spends its output cap on reasoning alone, including
	// after earlier tools or an engine resume. It is disabled by default.
	RecoverReasoningOutputLimit bool `yaml:"recover_reasoning_output_limit,omitempty" json:"recover_reasoning_output_limit,omitempty"`
	// ReasoningOutputRecoveryEffort overrides only a fresh turn's first-generation
	// recovery when no explicit effort is set. Mid-turn and resumed recovery keep
	// the original effort, including omission.
	ReasoningOutputRecoveryEffort string `yaml:"reasoning_output_recovery_effort,omitempty" json:"reasoning_output_recovery_effort,omitempty"`
	// ScheduleMinIntervalSeconds is the shortest cadence a schedule may
	// use. Zero or negative is repaired to the default so a hand-edit
	// cannot arm a sub-second loop.
	ScheduleMinIntervalSeconds int `yaml:"schedule_min_interval_seconds" json:"schedule_min_interval_seconds"`
	// ScheduleTickMS is how often the engine looks for due schedules.
	// Zero or negative is repaired to the default so the ticker cannot
	// silently stop.
	ScheduleTickMS int `yaml:"schedule_tick_ms" json:"schedule_tick_ms"`
	// ScheduleMaxActive is how many schedule runs may execute at once.
	// Overflow waits for the next tick. Zero or negative is repaired to
	// the default so a hand-edit cannot refuse every fire or unbounded
	// fan-out.
	ScheduleMaxActive   int    `yaml:"schedule_max_active" json:"schedule_max_active"`
	ScheduleAnswerCheck bool   `yaml:"schedule_answer_check" json:"schedule_answer_check"`
	ScheduleAnswerModel string `yaml:"schedule_answer_model" json:"schedule_answer_model"`
	// PolicyReasoningEffort is the schedule-claim and wake-permission
	// classifiers' thinking level: blank (DefaultAuxiliaryReasoning),
	// inherit, none, low, medium or high. Unknown values are repaired to blank.
	PolicyReasoningEffort string `yaml:"policy_reasoning_effort" json:"policy_reasoning_effort"`
}

// AgentTimeout is the per-sub-agent watchdog duration.
func (s SwarmConfig) AgentTimeout() time.Duration {
	if s.AgentTimeoutSeconds <= 0 {
		return DefaultAgentTimeoutSeconds * time.Second
	}
	return time.Duration(s.AgentTimeoutSeconds) * time.Second
}

// ProgressInterval is the gap between progress pulses during a running turn.
func (s SwarmConfig) ProgressInterval() time.Duration {
	if s.ProgressIntervalSeconds <= 0 {
		return DefaultProgressIntervalSeconds * time.Second
	}
	return time.Duration(s.ProgressIntervalSeconds) * time.Second
}

// DeltaCoalesce is how long streamed tokens wait to be sent as one event.
func (s SwarmConfig) DeltaCoalesce() time.Duration {
	if s.DeltaCoalesceMS <= 0 {
		return time.Duration(DefaultDeltaCoalesceMS) * time.Millisecond
	}
	return time.Duration(s.DeltaCoalesceMS) * time.Millisecond
}

// ManagerIterations is the manager's ReAct cap, and the amount a confirmed
// continuation adds. Zero or negative falls back to the default so a
// hand-edited file cannot leave a turn with no rounds at all.
func (s SwarmConfig) ManagerIterations() int {
	if s.ManagerMaxIterations <= 0 {
		return DefaultManagerIterations
	}
	return s.ManagerMaxIterations
}

// ContextBudget is the rune count that the /compact hint treats as full.
func (s SwarmConfig) ContextBudget() int {
	if s.ContextCharBudget <= 0 {
		return DefaultContextCharBudget
	}
	return s.ContextCharBudget
}

// CompactKeep is how many recent replay messages stay verbatim.
func (s SwarmConfig) CompactKeep() int {
	if s.CompactKeepMessages <= 0 {
		return DefaultCompactKeepMessages
	}
	return s.CompactKeepMessages
}

// AutoCompactLimit is the prompt-token budget that triggers in-turn
// compression. Zero or negative falls back to the default.
func (s SwarmConfig) AutoCompactLimit() int {
	if s.AutoCompactTokens <= 0 {
		return DefaultAutoCompactTokens
	}
	return s.AutoCompactTokens
}

// ResolveTitle is which endpoint names a conversation. Empty provider and
// model follow the conversation; a model with no provider stays on the
// conversation's endpoint; a provider with no model uses that endpoint's
// configured default.
func (s SwarmConfig) ResolveTitle(providerID, model string) (string, string) {
	return resolveAuxiliary(s.TitleProvider, s.TitleModel, providerID, model)
}

// ResolveCompact is which endpoint folds older replay. Same pin rules as
// ResolveTitle: empty follows the conversation.
func (s SwarmConfig) ResolveCompact(providerID, model string) (string, string) {
	return resolveAuxiliary(s.CompactProvider, s.CompactModel, providerID, model)
}

func resolveAuxiliary(pinProvider, pinModel, fallbackProvider, fallbackModel string) (string, string) {
	p := strings.TrimSpace(pinProvider)
	m := strings.TrimSpace(pinModel)
	if p == "" {
		p = fallbackProvider
	}
	if m == "" && strings.TrimSpace(pinProvider) == "" && strings.TrimSpace(pinModel) == "" {
		m = fallbackModel
	}
	return p, m
}

// GoalAutoTurns is how many consecutive engine-started turns may pursue an
// open standing objective. Zero or negative falls back to the default.
func (s SwarmConfig) GoalAutoTurns() int {
	if s.GoalMaxAutoTurns <= 0 {
		return DefaultGoalMaxAutoTurns
	}
	return s.GoalMaxAutoTurns
}

// GoalSessionIterations is the manager ReAct slice while a standing
// objective is open. Zero or negative falls back to the default.
func (s SwarmConfig) GoalSessionIterations() int {
	if s.GoalSessionMaxIterations <= 0 {
		return DefaultGoalSessionMaxIterations
	}
	return s.GoalSessionMaxIterations
}

// GoalCompactPercent is the context fullness (1-100) that triggers compact
// before a goal auto-continue. Zero or negative falls back to the default.
func (s SwarmConfig) GoalCompactPercent() int {
	if s.GoalAutoCompactPercent <= 0 {
		return DefaultGoalAutoCompactPercent
	}
	if s.GoalAutoCompactPercent > 100 {
		return 100
	}
	return s.GoalAutoCompactPercent
}

// ScheduleMinInterval is the shortest cadence a schedule may use. Zero
// or negative falls back to the default.
func (s SwarmConfig) ScheduleMinInterval() time.Duration {
	if s.ScheduleMinIntervalSeconds <= 0 {
		return DefaultScheduleMinIntervalSeconds * time.Second
	}
	return time.Duration(s.ScheduleMinIntervalSeconds) * time.Second
}

// ScheduleTick is how often the engine looks for due schedules. Zero or
// negative falls back to the default.
func (s SwarmConfig) ScheduleTick() time.Duration {
	if s.ScheduleTickMS <= 0 {
		return time.Duration(DefaultScheduleTickMS) * time.Millisecond
	}
	return time.Duration(s.ScheduleTickMS) * time.Millisecond
}

// MaxActiveSchedules is how many schedule runs may execute at once. Zero
// or negative falls back to the default.
func (s SwarmConfig) MaxActiveSchedules() int {
	if s.ScheduleMaxActive <= 0 {
		return DefaultScheduleMaxActive
	}
	return s.ScheduleMaxActive
}

// ProxyConfig is the outbound proxy applied to network tools.
type ProxyConfig struct {
	HTTP    string `yaml:"http" json:"http"`
	HTTPS   string `yaml:"https" json:"https"`
	NoProxy string `yaml:"no_proxy" json:"no_proxy"`
}

// Enabled reports whether any proxy is configured.
func (p ProxyConfig) Enabled() bool {
	return strings.TrimSpace(p.HTTP) != "" || strings.TrimSpace(p.HTTPS) != ""
}

// ToolsConfig controls the agents' toolset.
//
// Both lists record exceptions to a tool's default rather than enumerating the
// whole toolset, so a tool added in a later release behaves sensibly without
// anyone editing their config file: Disabled switches off a tool that is on by
// default, Enabled switches on one that is off by default (those need an
// external dependency, so they are opt-in).
type ToolsConfig struct {
	Disabled            []string    `yaml:"disabled" json:"disabled"`
	Enabled             []string    `yaml:"enabled" json:"enabled"`
	Proxy               ProxyConfig `yaml:"proxy" json:"proxy"`
	WebSearchMaxResults int         `yaml:"web_search_max_results" json:"web_search_max_results"`
	WebExecution        string      `yaml:"web_execution" json:"web_execution"`
	// ResultMaxChars caps the text one workspace tool call hands the model.
	// Zero or negative is repaired to DefaultToolResultMaxChars.
	ResultMaxChars int `yaml:"result_max_chars" json:"result_max_chars"`
}

// IsDisabled reports whether the named tool has been explicitly switched off.
func (t ToolsConfig) IsDisabled(name string) bool {
	return contains(t.Disabled, name)
}

// IsEnabled reports whether the named tool has been explicitly switched on.
func (t ToolsConfig) IsEnabled(name string) bool {
	return contains(t.Enabled, name)
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// LogConfig configures slog.
type LogConfig struct {
	// Level is one of debug, info, warn, error.
	Level string `yaml:"level" json:"level"`
}

// Defaults, all overridable from the config file.
const (
	DefaultAddr = "127.0.0.1:8787"
	// DefaultRequestTimeout is how long a model call may stay silent
	// after the response has started.
	DefaultRequestTimeout = 5 * time.Minute
	// DefaultFirstByteTimeout is how long we wait for the response to
	// start. A dead HTTP/2 connection otherwise sits for the whole stream
	// idle budget before anyone hears about it.
	DefaultFirstByteTimeout    = 30 * time.Second
	DefaultMaxConcurrent       = 6
	DefaultAgentTimeoutSeconds = 3600
	DefaultMaxTurns            = 200
	DefaultManagerIterations   = 200
	// A pulse every few seconds is frequent enough that a silent swarm still
	// looks alive, and rare enough to be invisible next to streamed tokens.
	DefaultProgressIntervalSeconds = 5
	// One pulse per 50ms is ~20 frames a second: fast enough that streamed
	// text still looks live, slow enough that a five-agent swarm does not
	// spend the UI's whole budget redrawing the same markdown.
	DefaultDeltaCoalesceMS = 50
	// ~20k tokens of conversation the model still has to re-read. Past this
	// the /compact command starts looking urgent; the human still chooses.
	DefaultContextCharBudget   = 80_000
	DefaultCompactKeepMessages = 6
	// Used only when the model has not reported a context window. A confirmed
	// window compresses at GoalAutoCompactPercent of that window instead.
	DefaultAutoCompactTokens = 80_000
	// Room for the completion under a confirmed window. 80% of a 32k window
	// would still leave the next answer nowhere to land.
	DefaultCompactOutputReserveTokens = 8_192
	// Room for a thinking trace and the tool call or answer after it.
	// A 2k default is what a thinking model burns before it says anything.
	DefaultMaxCompletionTokens = 64_000
	// Enough consecutive auto-turns to finish a real objective; not enough
	// to burn a weekend if the manager never calls complete_goal.
	DefaultGoalMaxAutoTurns         = 12
	DefaultGoalSessionMaxIterations = 40
	DefaultGoalAutoCompactPercent   = 80
	// Floor for a schedule cadence so a hand-edit cannot arm a loop
	// faster than a human can cancel it.
	DefaultScheduleMinIntervalSeconds = 30
	// Once a second is frequent enough that a due wake is not a minute
	// late, and rare enough that idle SQLite lookups stay cheap.
	DefaultScheduleTickMS    = 1000
	DefaultScheduleMaxActive = 32
	DefaultWebSearchResults  = 8
	DefaultProviderID        = "default"
	DefaultLogLevel          = "info"
	// Listing models is a cheap GET; a chat-length timeout would leave the
	// Settings dialog spinning on a hung endpoint.
	DefaultDiscoverTimeout = 15 * time.Second
	// About 800 tokens: enough for a dozen dense notes, small enough that
	// every turn can afford to carry them.
	DefaultMemoryCharLimit = 2200
	// Always-loaded notes state facts, preferences, constraints or pointers.
	// Procedures stay in skills; only applicability rides in the prompt.
	DefaultMemoryEntryMax      = 360
	DefaultReviewMaxIterations = 8
	// DefaultTidyMaxIterations caps the Memory panel's catalog reviewer. A
	// post-turn review is a handful of writes; a tidy is the whole index.
	DefaultTidyMaxIterations   = 24
	DefaultSkillsIndexMax      = 50
	DefaultSkillStaleDays      = 90
	DefaultMemoryNotifications = MemoryNotifyOn
	dirPerm                    = 0o700
	filePerm                   = 0o600
)

// Default returns the configuration a fresh install starts with. The single
// provider is intentionally blank: the UI walks the user through filling it in,
// and OPENAI_* environment variables seed it when present.
func Default() *Config {
	return &Config{
		mu:     &sync.RWMutex{},
		Server: ServerConfig{Addr: DefaultAddr, OpenBrowser: true},
		Models: ModelsConfig{
			Default: DefaultProviderID,
			Providers: []Provider{{
				ID:                      DefaultProviderID,
				Label:                   "",
				BaseURL:                 "",
				APIKey:                  "",
				Model:                   "",
				Catalog:                 []string{},
				TimeoutSeconds:          int(DefaultRequestTimeout / time.Second),
				FirstByteTimeoutSeconds: int(DefaultFirstByteTimeout / time.Second),
			}},
		},
		Swarm: SwarmConfig{
			MaxConcurrent:              DefaultMaxConcurrent,
			AgentTimeoutSeconds:        DefaultAgentTimeoutSeconds,
			MaxTurns:                   DefaultMaxTurns,
			ManagerMaxIterations:       DefaultManagerIterations,
			ProgressIntervalSeconds:    DefaultProgressIntervalSeconds,
			DeltaCoalesceMS:            DefaultDeltaCoalesceMS,
			AutoTitle:                  true,
			Graph:                      true,
			ContextCharBudget:          DefaultContextCharBudget,
			CompactKeepMessages:        DefaultCompactKeepMessages,
			AutoCompactTokens:          DefaultAutoCompactTokens,
			GoalMaxAutoTurns:           DefaultGoalMaxAutoTurns,
			GoalSessionMaxIterations:   DefaultGoalSessionMaxIterations,
			GoalAutoCompactPercent:     DefaultGoalAutoCompactPercent,
			CompactOutputReserveTokens: DefaultCompactOutputReserveTokens,
			MaxCompletionTokens:        DefaultMaxCompletionTokens,
			ScheduleMinIntervalSeconds: DefaultScheduleMinIntervalSeconds,
			ScheduleTickMS:             DefaultScheduleTickMS,
			ScheduleMaxActive:          DefaultScheduleMaxActive,
			ScheduleAnswerCheck:        true,
			ScheduleAnswerModel:        DefaultScheduleAnswerModel,
		},
		MCP: MCPConfig{DirectLoadPercent: DefaultMCPDirectLoadPercent},
		Tools: ToolsConfig{
			WebExecution:        WebExecutionAuto,
			Disabled:            []string{},
			Enabled:             []string{},
			WebSearchMaxResults: DefaultWebSearchResults,
			ResultMaxChars:      DefaultToolResultMaxChars,
		},
		Memory: MemoryConfig{
			Enabled:               true,
			AutoReview:            true,
			AutoDream:             true,
			RelevantContext:       true,
			CharLimit:             DefaultMemoryCharLimit,
			EntryMax:              DefaultMemoryEntryMax,
			ReviewMaxIterations:   DefaultReviewMaxIterations,
			ReviewReasoningEffort: ReasoningDefault,
			SkillsIndexMax:        DefaultSkillsIndexMax,
			SkillStaleDays:        DefaultSkillStaleDays,
			NotePruneInactiveDays: DefaultNotePruneDays,
			Notifications:         DefaultMemoryNotifications,
		},
		Log: LogConfig{Level: DefaultLogLevel},
		UI: UIConfig{
			Locale:         DefaultLocale,
			Font:           DefaultFont,
			UIFontSize:     DefaultUIFontSize,
			ContentFont:    DefaultContentFont,
			FontSize:       DefaultFontSize,
			CodeFont:       DefaultCodeFont,
			CodeFontSize:   DefaultCodeFontSize,
			ContentWidth:   DefaultContentWidth,
			TranscriptMode: DefaultTranscriptMode,
			Palette:        DefaultPalette,
		},
		Remote: RemoteConfig{
			AuthMode:     RemoteAuthAccount,
			Enabled:      false,
			HubURL:       DefaultGatewayOrigin,
			ThreadLimit:  DefaultRemoteThreadLimit,
			SummaryChars: DefaultRemoteSummaryChars,
			OpenTurns:    DefaultRemoteOpenTurns,
			EventChars:   DefaultRemoteEventChars,
			WatchEvents:  DefaultRemoteWatchEvents,
			KeepAwake:    DefaultRemoteKeepAwake,
		},
		Clients: DefaultClients(),
		Speech:  DefaultSpeech(),
	}
}

// DefaultDataDir is ZWAI_HOME when set, else ~/.zwai-swarm.
func DefaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv(EnvDataDir)); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".zwai-swarm"
	}
	return filepath.Join(home, ".zwai-swarm")
}

// Load reads the config file under dataDir, creating the directory tree and a
// default config file when they do not exist yet. An empty dataDir means
// DefaultDataDir.
func Load(dataDir string) (*Config, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = DefaultDataDir()
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("config: resolve data dir: %w", err)
	}
	for _, d := range []string{
		abs,
		filepath.Join(abs, workspacesDirName),
		filepath.Join(abs, projectsDirName),
		filepath.Join(abs, inputsDirName),
		filepath.Join(abs, remoteDirName),
	} {
		if err := os.MkdirAll(d, dirPerm); err != nil {
			return nil, fmt.Errorf("config: create %s: %w", d, err)
		}
	}

	cfg := Default()
	cfg.dataDir = abs

	raw, err := os.ReadFile(filepath.Join(abs, FileName))
	switch {
	case err == nil:
		// Existing libraries historically used these behaviors when the
		// switches were absent. Fresh files write their explicit defaults.
		cfg.Swarm.ComposerPredictions = true
		cfg.Swarm.SelectionTranslation = true
		cfg.Speech.Input.GatewayDisabled = false
		cfg.Speech.Output.GatewayDisabled = false
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("config: parse %s: %w", filepath.Join(abs, FileName), err)
		}
	case os.IsNotExist(err):
		// first run: fall through and write the seeded defaults below
	default:
		return nil, fmt.Errorf("config: read: %w", err)
	}

	cfg.dataDir = abs
	cfg.seedFromEnv()
	cfg.repairUnrecognized()
	if err := cfg.validateRemoteAuth(); err != nil {
		return nil, err
	}
	if err := cfg.validateProviders(); err != nil {
		return nil, err
	}
	if err := cfg.ModelTimeouts.validate(); err != nil {
		return nil, err
	}
	if err := cfg.validateDefaultSource(); err != nil {
		return nil, err
	}
	if err := cfg.validateWebExecution(); err != nil {
		return nil, err
	}
	if err := cfg.validateMCP(); err != nil {
		return nil, err
	}
	if err := cfg.validateProduct(); err != nil {
		return nil, err
	}
	if err := cfg.validateSpeech(); err != nil {
		return nil, err
	}
	cfg.normalize()
	cfg.refreshRepairCurrents()

	// An existing file is rewritten only after an unrecognized value was
	// removed, so the next launch does not clear the same setting again.
	if os.IsNotExist(err) || len(cfg.repairs) > 0 {
		if err := cfg.Save(); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// seedFromEnv fills blank provider fields from OPENAI_* variables. It only
// fills blanks, so it can never silently override what a user configured in
// the UI, and no endpoint or model name is baked into the binary.
func (c *Config) seedFromEnv() {
	base := firstEnv("ZWAI_MODEL_BASE_URL", "OPENAI_BASE_URL")
	key := firstEnv("ZWAI_MODEL_API_KEY", "OPENAI_API_KEY")
	name := firstEnv("ZWAI_MODEL_NAME", "OPENAI_MODEL")
	if base == "" && key == "" && name == "" {
		return
	}
	if len(c.Models.Providers) == 0 {
		c.Models.Providers = []Provider{{ID: DefaultProviderID}}
	}
	idx := c.providerIndex(c.Models.Default)
	if idx < 0 {
		idx = 0
	}
	p := &c.Models.Providers[idx]
	if strings.TrimSpace(p.BaseURL) == "" {
		p.BaseURL = base
	}
	if strings.TrimSpace(p.APIKey) == "" {
		p.APIKey = key
	}
	if strings.TrimSpace(p.Model) == "" {
		p.Model = name
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// normalize repairs a hand-edited or partially-filled config so the rest of
// the process never has to second-guess it.
func (c *Config) normalize() {
	c.normalizeProduct()
	d := Default()
	if strings.TrimSpace(c.Server.Addr) == "" {
		c.Server.Addr = d.Server.Addr
	}
	if c.Swarm.MaxConcurrent <= 0 {
		c.Swarm.MaxConcurrent = d.Swarm.MaxConcurrent
	}
	if c.Swarm.AgentTimeoutSeconds <= 0 {
		c.Swarm.AgentTimeoutSeconds = d.Swarm.AgentTimeoutSeconds
	}
	if c.Swarm.MaxTurns <= 0 {
		c.Swarm.MaxTurns = d.Swarm.MaxTurns
	}
	if c.Swarm.ManagerMaxIterations <= 0 {
		c.Swarm.ManagerMaxIterations = d.Swarm.ManagerMaxIterations
	}
	if c.Swarm.ProgressIntervalSeconds <= 0 {
		c.Swarm.ProgressIntervalSeconds = d.Swarm.ProgressIntervalSeconds
	}
	if c.Swarm.DeltaCoalesceMS <= 0 {
		c.Swarm.DeltaCoalesceMS = d.Swarm.DeltaCoalesceMS
	}
	if c.Swarm.ContextCharBudget <= 0 {
		c.Swarm.ContextCharBudget = d.Swarm.ContextCharBudget
	}
	if c.Swarm.CompactKeepMessages <= 0 {
		c.Swarm.CompactKeepMessages = d.Swarm.CompactKeepMessages
	}
	if c.Swarm.AutoCompactTokens <= 0 {
		c.Swarm.AutoCompactTokens = d.Swarm.AutoCompactTokens
	}
	if c.Swarm.GoalMaxAutoTurns <= 0 {
		c.Swarm.GoalMaxAutoTurns = d.Swarm.GoalMaxAutoTurns
	}
	if c.Swarm.GoalSessionMaxIterations <= 0 {
		c.Swarm.GoalSessionMaxIterations = d.Swarm.GoalSessionMaxIterations
	}
	if c.Swarm.GoalAutoCompactPercent <= 0 {
		c.Swarm.GoalAutoCompactPercent = d.Swarm.GoalAutoCompactPercent
	} else if c.Swarm.GoalAutoCompactPercent > 100 {
		c.Swarm.GoalAutoCompactPercent = 100
	}
	if c.Swarm.CompactOutputReserveTokens <= 0 {
		c.Swarm.CompactOutputReserveTokens = d.Swarm.CompactOutputReserveTokens
	}
	if c.Swarm.MaxCompletionTokens <= 0 {
		c.Swarm.MaxCompletionTokens = d.Swarm.MaxCompletionTokens
	}
	if c.Swarm.ScheduleMinIntervalSeconds <= 0 {
		c.Swarm.ScheduleMinIntervalSeconds = d.Swarm.ScheduleMinIntervalSeconds
	}
	if c.Swarm.ScheduleTickMS <= 0 {
		c.Swarm.ScheduleTickMS = d.Swarm.ScheduleTickMS
	}
	if c.Swarm.ScheduleMaxActive <= 0 {
		c.Swarm.ScheduleMaxActive = d.Swarm.ScheduleMaxActive
	}
	c.Swarm.DefaultReasoningEffort = NormalizeReasoning(c.Swarm.DefaultReasoningEffort)
	c.Swarm.PolicyReasoningEffort = NormalizeAuxiliaryReasoning(c.Swarm.PolicyReasoningEffort)
	c.Swarm.ScheduleAnswerModel = NormalizeScheduleAnswerModel(c.Swarm.ScheduleAnswerModel)
	c.Swarm.ReasoningOutputRecoveryEffort = NormalizeReasoning(c.Swarm.ReasoningOutputRecoveryEffort)
	if c.Tools.WebSearchMaxResults <= 0 {
		c.Tools.WebSearchMaxResults = d.Tools.WebSearchMaxResults
	}
	if c.Tools.ResultMaxChars <= 0 {
		c.Tools.ResultMaxChars = d.Tools.ResultMaxChars
	}
	// Budgets and preferences are normalized. The two switches are booleans a user may
	// legitimately have set to false, and "repairing" a false to the default
	// would turn memory back on behind their back.
	if c.Memory.CharLimit <= 0 {
		c.Memory.CharLimit = d.Memory.CharLimit
	}
	if c.Memory.EntryMax <= 0 {
		c.Memory.EntryMax = d.Memory.EntryMax
	} else if c.Memory.EntryMax > c.Memory.CharLimit {
		c.Memory.EntryMax = c.Memory.CharLimit
	}
	if c.Memory.ReviewMaxIterations <= 0 {
		c.Memory.ReviewMaxIterations = d.Memory.ReviewMaxIterations
	}
	c.Memory.ReviewReasoningEffort = normalizeReviewReasoning(c.Memory.ReviewReasoningEffort)
	if c.Memory.SkillsIndexMax <= 0 {
		c.Memory.SkillsIndexMax = d.Memory.SkillsIndexMax
	}
	if c.Memory.SkillStaleDays <= 0 {
		c.Memory.SkillStaleDays = d.Memory.SkillStaleDays
	}
	retention := c.Memory.NoteRetention()
	c.Memory.NotePruneInactiveDays, c.Memory.NotePruneMaxUses = retention.InactiveDays, retention.MaxUses
	switch c.Memory.Notifications {
	case MemoryNotifyOff, MemoryNotifyOn, MemoryNotifyVerbose:
	default:
		c.Memory.Notifications = d.Memory.Notifications
	}
	// A nil slice marshals to JSON null, which the settings UI would have to
	// guard on every read; keep the wire shape a list.
	if c.Tools.Disabled == nil {
		c.Tools.Disabled = []string{}
	}
	if c.Tools.Enabled == nil {
		c.Tools.Enabled = []string{}
	}
	if strings.TrimSpace(c.Log.Level) == "" {
		c.Log.Level = d.Log.Level
	}
	c.UI.Normalize()
	if len(c.Models.Providers) == 0 {
		c.Models.Providers = d.Models.Providers
	}
	// de-duplicate ids and give anonymous providers one, so the UI can address
	// every row and Save round-trips.
	seen := map[string]bool{}
	for i := range c.Models.Providers {
		p := &c.Models.Providers[i]
		p.ID = strings.TrimSpace(p.ID)
		if p.ID == "" || seen[p.ID] {
			p.ID = fmt.Sprintf("provider-%d", i+1)
		}
		seen[p.ID] = true
		if p.TimeoutSeconds <= 0 {
			p.TimeoutSeconds = int(DefaultRequestTimeout / time.Second)
		}
		if p.FirstByteTimeoutSeconds <= 0 {
			p.FirstByteTimeoutSeconds = int(DefaultFirstByteTimeout / time.Second)
		}
		if p.ContextWindow < 0 {
			p.ContextWindow = 0
		}
		p.Catalog = uniqueModels(p.Catalog)
		p.ModelContext = cleanModelContext(p.ModelContext)
		p.ModelReasoningEfforts = cleanModelReasoningEfforts(p.ModelReasoningEfforts)
		// true is the default. Writing it would make every save grow a key
		// that means the same as leaving it out.
		if p.Enabled != nil && *p.Enabled {
			p.Enabled = nil
		}
	}
	if c.providerIndex(c.Models.Default) < 0 {
		c.Models.Default = c.Models.Providers[0].ID
	}
	// A hidden default would start new conversations on a model the picker
	// does not offer. Point default at the first endpoint still listed.
	if i := c.providerIndex(c.Models.Default); i >= 0 && !c.Models.Providers[i].Listed() {
		for _, p := range c.Models.Providers {
			if p.Listed() {
				c.Models.Default = p.ID
				break
			}
		}
	}
	c.Swarm.TitleProvider = strings.TrimSpace(c.Swarm.TitleProvider)
	c.Swarm.TitleModel = strings.TrimSpace(c.Swarm.TitleModel)
	if c.Swarm.TitleProvider != "" && c.providerIndex(c.Swarm.TitleProvider) < 0 {
		// A deleted endpoint must not keep naming conversations against a
		// ghost id; fall back to the conversation's own model.
		c.Swarm.TitleProvider = ""
		c.Swarm.TitleModel = ""
	}
	c.Swarm.CompactProvider = strings.TrimSpace(c.Swarm.CompactProvider)
	c.Swarm.CompactModel = strings.TrimSpace(c.Swarm.CompactModel)
	if c.Swarm.CompactProvider != "" && c.providerIndex(c.Swarm.CompactProvider) < 0 {
		c.Swarm.CompactProvider = ""
		c.Swarm.CompactModel = ""
	}
	c.settleDefaultSource()
	c.normalizeRemote()
	c.normalizeSearch()
	c.normalizeClients()
	c.normalizeSpeech()
	c.TaskPanels = c.TaskPanels.WithDefaults()
}

func (c *Config) providerIndex(id string) int {
	for i, p := range c.Models.Providers {
		if p.ID == id {
			return i
		}
	}
	return -1
}

// Provider looks up a provider by id; an empty id means the default one.
func (c *Config) Provider(id string) (Provider, bool) {
	m := c.ModelsSnapshot()
	if strings.TrimSpace(id) == "" {
		id = m.Default
	}
	for _, p := range m.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// DefaultProvider returns the provider new conversations use.
func (c *Config) DefaultProvider() (Provider, bool) { return c.Provider("") }

// Configured reports whether the app can actually run a turn. The UI shows a
// setup banner until this is true.
func (c *Config) Configured() bool {
	p, ok := c.DefaultProvider()
	return ok && p.Ready()
}

// DataDir is the directory this config was loaded from.
func (c *Config) DataDir() string { return c.dataDir }

// Path is the config file's full path.
func (c *Config) Path() string { return filepath.Join(c.dataDir, FileName) }

// DBPath is the SQLite database file's full path.
func (c *Config) DBPath() string { return filepath.Join(c.dataDir, "zwai.db") }

// Save writes the config back to disk atomically, so a crash mid-write cannot
// leave a truncated file that fails to parse on the next start.
func (c *Config) Save() error {
	return c.Update(func(*Config) error { return nil })
}

func (c *Config) save() error {
	if err := c.validateRemoteAuth(); err != nil {
		return err
	}
	if err := c.validateProviders(); err != nil {
		return err
	}
	if err := c.ModelTimeouts.validate(); err != nil {
		return err
	}
	if err := c.validateDefaultSource(); err != nil {
		return err
	}
	if err := c.validateWebExecution(); err != nil {
		return err
	}
	if err := c.validateMCP(); err != nil {
		return err
	}
	if err := c.validateProduct(); err != nil {
		return err
	}
	if err := c.validateSpeech(); err != nil {
		return err
	}
	if strings.TrimSpace(c.dataDir) == "" {
		return fmt.Errorf("config: no data dir; load the config before saving it")
	}
	c.normalize()
	raw, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}
	if err := os.MkdirAll(c.dataDir, dirPerm); err != nil {
		return fmt.Errorf("config: create %s: %w", c.dataDir, err)
	}
	tmp := c.Path() + ".tmp"
	if err := os.WriteFile(tmp, raw, filePerm); err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	if err := os.Rename(tmp, c.Path()); err != nil {
		return fmt.Errorf("config: replace: %w", err)
	}
	return nil
}

// Replace overwrites the mutable parts of c with those of next and persists
// the result. The data directory is never taken from the caller: it is where
// this config already lives.
func (c *Config) Replace(next *Config) error {
	if next == nil {
		return fmt.Errorf("config: nothing to apply")
	}
	snapshot := next.Snapshot()
	return c.Update(func(candidate *Config) error { candidate.publish(snapshot); return nil })
}

// SlogLevel maps the configured level name to its slog value, defaulting to
// info for anything unrecognized.
func (c *Config) SlogLevel() int {
	switch strings.ToLower(strings.TrimSpace(c.Log.Level)) {
	case "debug":
		return -4
	case "warn", "warning":
		return 4
	case "error":
		return 8
	default:
		return 0
	}
}
