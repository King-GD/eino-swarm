package server

import (
	"errors"
	"maps"
	"net/http"
	"reflect"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/speech"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/gin-gonic/gin"
)

// fileEntryAlias lets the files handler extend engine.FileEntry without the
// engine depending on the HTTP layer.
type fileEntryAlias = engine.FileEntry

// metaView is what the UI reads once at startup to decide what to render:
// whether setup is still needed, which shell it is in, and what this build can
// do.
type metaView struct {
	ModelPolicy     provider.ModelPolicy   `json:"model_policy"`
	Startup         string                 `json:"startup"`
	Restore         engine.RestoreProgress `json:"restore"`
	Version         string                 `json:"version"`
	Mode            string                 `json:"mode"`
	Mock            bool                   `json:"mock"`
	Configured      bool                   `json:"configured"`
	DefaultProvider string                 `json:"default_provider"`
	// AccountModels is the signed-in server account's model access. It lets
	// the UI send a new user to sign-in first, and explain why server models
	// are missing when they are.
	AccountModels    remote.AccountModelsState      `json:"account_models"`
	ReasoningLevels  []string                       `json:"reasoning_levels"`
	ModelsRevision   uint64                         `json:"models_revision"`
	DataDir          string                         `json:"data_dir"`
	Capabilities     map[string]bool                `json:"capabilities"`
	Swarm            config.SwarmConfig             `json:"swarm"`
	Locale           string                         `json:"locale"`
	ProductMode      string                         `json:"product_mode"`
	UI               config.UIConfig                `json:"ui"`
	Clients          []PresenceClient               `json:"clients"`
	DataGeneration   int64                          `json:"data_generation"`
	Speech           speech.SnapshotView            `json:"speech"`
	SpeechBySource   map[string]speech.SnapshotView `json:"speech_by_source,omitempty"`
	ProjectsRevision string                         `json:"projects_revision"`
}

func (s *Server) getMeta(c *gin.Context) {
	startup, progress := s.engine.StartupStatus()
	generation, err := s.engine.DataGeneration()
	if err != nil {
		s.fail(c, err)
		return
	}
	cfg := s.engine.Config().Snapshot()
	pool := s.engine.Providers()
	account := s.remote.AccountModels()
	defaultProvider := pool.DefaultProviderID()
	clients := s.Clients()
	voice := s.speechService()
	if clients == nil {
		clients = []PresenceClient{}
	}
	c.JSON(http.StatusOK, metaView{
		ModelPolicy: s.engine.ModelPolicyView(),
		Startup:     startup, Restore: progress,
		Version:         s.opts.Version,
		Mode:            s.opts.Mode,
		Mock:            pool.IsMock(),
		Configured:      pool.IsMock() || defaultProvider != "" && (cfg.Configured() || account.State == remote.AccountReady),
		DefaultProvider: defaultProvider,
		AccountModels:   account,
		ReasoningLevels: config.ReasoningEfforts(),
		ModelsRevision:  pool.CatalogRevision(),
		DataDir:         cfg.DataDir(),
		Capabilities: map[string]bool{
			// The UI hides affordances it cannot deliver rather than showing
			// buttons that fail: revealing a file needs a desktop shell,
			// opening a URL in the system browser does too, and a
			// project's memory switch would promise nothing while memory is
			// off for the whole install.
			"reveal":          s.opts.Reveal != nil,
			"open_url":        s.opts.OpenURL != nil,
			"memory":          cfg.Memory.Enabled,
			"restart_handoff": true,
		},
		Swarm:            cfg.Swarm,
		Locale:           cfg.UI.Locale,
		ProductMode:      cfg.Product.Resolved(),
		UI:               cfg.UI,
		Clients:          clients,
		DataGeneration:   generation,
		Speech:           voice.Snapshot(),
		SpeechBySource:   voice.AccountSnapshots(),
		ProjectsRevision: s.engine.ProjectsRevision(),
	})
}

// settingsView is the editable configuration. The API key is write-only: it is
// returned as a "set / not set" flag so the settings dialog can show that one
// exists without handing it back out to anything that can read the endpoint.
type settingsView struct {
	ModelPolicy provider.ModelPolicy `json:"model_policy"`
	Server      config.ServerConfig  `json:"server"`
	Models      struct {
		Bindings            map[string]config.ModelRef `json:"bindings,omitempty"`
		Default             string                     `json:"default"`
		DefaultSource       string                     `json:"default_source"`
		AccountModel        string                     `json:"account_model,omitempty"`
		AccountPresentation string                     `json:"account_presentation,omitempty"`
		Providers           []providerView             `json:"providers"`
	} `json:"models"`
	Swarm       config.SwarmConfig       `json:"swarm"`
	Tools       config.ToolsConfig       `json:"tools"`
	Memory      config.MemoryConfig      `json:"memory"`
	Personality config.PersonalityConfig `json:"personality"`
	Log         config.LogConfig         `json:"log"`
	UI          config.UIConfig          `json:"ui"`
	Remote      config.RemoteConfig      `json:"remote"`
	Search      config.SearchConfig      `json:"search"`
	Clients     config.ClientsConfig     `json:"clients"`
	Speech      speechSettingsView       `json:"speech"`
	Product     struct {
		Mode string `json:"mode"`
	} `json:"product"`
	ModelTimeouts config.ModelTimeoutConfig `json:"model_timeouts"`
}

type providerView struct {
	APIMode                 string           `json:"api_mode"`
	BuiltinTools            []map[string]any `json:"builtin_tools"`
	ID                      string           `json:"id"`
	Label                   string           `json:"label"`
	BaseURL                 string           `json:"base_url"`
	Model                   string           `json:"model"`
	Catalog                 []string         `json:"catalog"`
	TimeoutSeconds          int              `json:"timeout_seconds"`
	FirstByteTimeoutSeconds int              `json:"first_byte_timeout_seconds"`
	ContextWindow           int              `json:"context_window"`
	ModelContext            map[string]int   `json:"model_context"`
	HasAPIKey               bool             `json:"has_api_key"`
	Ready                   bool             `json:"ready"`
	Enabled                 bool             `json:"enabled"`
}

func toSettingsView(cfg *config.Config) settingsView {
	var v settingsView
	v.Server = cfg.Server
	v.Swarm = cfg.Swarm
	v.ModelTimeouts = cfg.ModelTimeouts
	v.Tools = cfg.Tools
	v.Memory = cfg.Memory
	v.Personality = cfg.Personality
	v.Log = cfg.Log
	v.UI = cfg.UI
	v.Remote = cfg.Remote
	v.Search = cfg.Search
	v.Clients = cfg.Clients
	v.Speech = toSpeechSettingsView(cfg.Speech)
	v.Product.Mode = cfg.Product.Resolved()
	v.Models.Default = cfg.Models.Default
	v.Models.DefaultSource = cfg.Models.DefaultSource
	v.Models.AccountModel = cfg.Models.AccountModel
	v.Models.AccountPresentation = cfg.Models.Presentation()
	for _, p := range cfg.Models.Providers {
		catalog := p.Catalog
		if catalog == nil {
			catalog = []string{}
		}
		windows := p.ModelContext
		if windows == nil {
			windows = map[string]int{}
		}
		builtinTools := p.BuiltinTools
		if builtinTools == nil {
			builtinTools = []map[string]any{}
		}
		v.Models.Providers = append(v.Models.Providers, providerView{
			APIMode:                 p.APIMode,
			BuiltinTools:            builtinTools,
			ID:                      p.ID,
			Label:                   p.Label,
			BaseURL:                 p.BaseURL,
			Model:                   p.Model,
			Catalog:                 catalog,
			TimeoutSeconds:          p.TimeoutSeconds,
			FirstByteTimeoutSeconds: p.FirstByteTimeoutSeconds,
			ContextWindow:           p.ContextWindow,
			ModelContext:            windows,
			HasAPIKey:               p.APIKey != "",
			Ready:                   p.Ready(),
			Enabled:                 p.Listed(),
		})
	}
	return v
}

// listedFlag stores "on" as nil so the yaml file stays quiet, and "off"
// as an explicit false. A later save that omits the field then keeps off.
func listedFlag(on bool) *bool {
	if on {
		return nil
	}
	off := false
	return &off
}

func (s *Server) getSettings(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"settings": s.currentSettingsView()})
}

type putSwarmSettings struct {
	config.SwarmConfig
	// An explicit non-positive value is invalid; an omitted cap keeps the current value.
	MaxConcurrent       *int `json:"max_concurrent"`
	AgentTimeoutSeconds *int `json:"agent_timeout_seconds"`
	// Absent keeps the stored choice. A missing bool would otherwise
	// unmarshal as false and turn the next-step call off.
	AutoTitle            *bool `json:"auto_title"`
	ComposerPredictions  *bool `json:"composer_predictions"`
	Graph                *bool `json:"graph"`
	SelectionTranslation *bool `json:"selection_translation"`
	// Omitted or null preserves the stored choice for older clients.
	IncrementalExecution *bool `json:"incremental_execution"`
	// Omitted or null preserves the choice. An explicit empty string clears it.
	DefaultReasoningEffort *string `json:"default_reasoning_effort"`
	// Absent keeps the stored choices when an older client saves the section.
	RecoverReasoningOutputLimit   *bool   `json:"recover_reasoning_output_limit"`
	ReasoningOutputRecoveryEffort *string `json:"reasoning_output_recovery_effort"`
	ScheduleAnswerCheck           *bool   `json:"schedule_answer_check"`
	ScheduleAnswerModel           *string `json:"schedule_answer_model"`
}

// putSettingsRequest mirrors settingsView, plus the optional new API key per
// provider. An absent api_key keeps whatever is stored; an empty string
// clears it. That distinction is why the field is a pointer.
type putSettingsRequest struct {
	Server *config.ServerConfig `json:"server"`
	Models *struct {
		Bindings *map[string]config.ModelRef `json:"bindings"`
		Default  string                      `json:"default"`
		// Absent keeps the stored source: the model list is saved from many
		// places and most of them do not know the field.
		DefaultSource *string `json:"default_source"`
		// Absent keeps the stored conversation model. Empty clears it.
		AccountModel *string `json:"account_model"`
		// Absent keeps the stored presentation. Empty means official.
		AccountPresentation *string `json:"account_presentation"`
		Providers           []struct {
			APIMode                 *string           `json:"api_mode"`
			BuiltinTools            *[]map[string]any `json:"builtin_tools"`
			ID                      string            `json:"id"`
			Label                   string            `json:"label"`
			BaseURL                 string            `json:"base_url"`
			Model                   string            `json:"model"`
			Catalog                 *[]string         `json:"catalog"`
			TimeoutSeconds          *int              `json:"timeout_seconds"`
			FirstByteTimeoutSeconds *int              `json:"first_byte_timeout_seconds"`
			ContextWindow           *int              `json:"context_window"`
			ModelContext            *map[string]int   `json:"model_context"`
			APIKey                  *string           `json:"api_key"`
			// Absent keeps the stored switch. A new id with no field stays
			// on. False is the only value that hides the endpoint.
			Enabled *bool `json:"enabled"`
		} `json:"providers"`
	} `json:"models"`
	ModelTimeouts *struct {
		FirstByteTimeoutSeconds  *int `json:"first_byte_timeout_seconds"`
		StreamIdleTimeoutSeconds *int `json:"stream_idle_timeout_seconds"`
	} `json:"model_timeouts"`
	Swarm       *putSwarmSettings         `json:"swarm"`
	Tools       *putToolsSettings         `json:"tools"`
	Memory      *putMemorySettings        `json:"memory"`
	Personality *config.PersonalityConfig `json:"personality"`
	Log         *config.LogConfig         `json:"log"`
	UI          *putUISettings            `json:"ui"`
	Remote      *config.RemoteConfig      `json:"remote"`
	Search      *config.SearchConfig      `json:"search"`
	Clients     *config.ClientsConfig     `json:"clients"`
	Product     *config.ProductConfig     `json:"product"`
	Speech      *putSpeechSettings        `json:"speech"`
}

// putMemorySettings preserves choices introduced after the original Memory form.
type putMemorySettings struct {
	config.MemoryConfig
	AutoDream             *bool  `json:"auto_dream"`
	RelevantContext       *bool  `json:"relevant_context"`
	AutoPruneNotes        *bool  `json:"auto_prune_notes"`
	NotePruneInactiveDays *int   `json:"note_prune_inactive_days"`
	NotePruneMaxUses      *int64 `json:"note_prune_max_uses"`
}

func (p putMemorySettings) apply(previous config.MemoryConfig) config.MemoryConfig {
	next := p.MemoryConfig
	next.AutoDream = previous.AutoDream
	next.RelevantContext = previous.RelevantContext
	if p.RelevantContext != nil {
		next.RelevantContext = *p.RelevantContext
	}
	next.AutoPruneNotes = previous.AutoPruneNotes
	next.NotePruneInactiveDays = previous.NotePruneInactiveDays
	next.NotePruneMaxUses = previous.NotePruneMaxUses
	if p.AutoDream != nil {
		next.AutoDream = *p.AutoDream
	}
	if p.AutoPruneNotes != nil {
		next.AutoPruneNotes = *p.AutoPruneNotes
	}
	if p.NotePruneInactiveDays != nil {
		next.NotePruneInactiveDays = *p.NotePruneInactiveDays
	}
	if p.NotePruneMaxUses != nil {
		next.NotePruneMaxUses = *p.NotePruneMaxUses
	}
	return next
}

// putUISettings carries the optional welcome flag beside the appearance
// fields. A missing bool would unmarshal as false and bring the first-run
// welcome back on every language change.
type putUISettings struct {
	config.UIConfig
	WelcomeDismissed *bool `json:"welcome_dismissed"`
	// ThemeIfUnset makes theme a migration: it is stored only while config.yaml
	// has none, so a tab's old localStorage cannot overwrite a choice another
	// window saved after this tab read /api/meta.
	ThemeIfUnset bool `json:"theme_if_unset"`
}

// uiOnly reports a save that touches nothing but chrome. Reloading the remote
// host for it would cancel a pending device login and drop a paired phone.
func (r putSettingsRequest) uiOnly() bool {
	if r.UI == nil {
		return false
	}
	r.UI = nil
	return reflect.ValueOf(r).IsZero()
}

var errNoModelProviders = errors.New("at least one model provider is required")

func (s *Server) putSettings(c *gin.Context) {
	var req putSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	if req.Swarm != nil && req.Swarm.MaxConcurrent != nil && *req.Swarm.MaxConcurrent < 1 {
		badRequest(c, "swarm.max_concurrent must be a whole number of at least 1")
		return
	}
	if m := req.Memory; m != nil {
		if m.NotePruneInactiveDays != nil && *m.NotePruneInactiveDays < 1 {
			badRequest(c, "memory.note_prune_inactive_days must be a whole number of at least 1")
			return
		}
		if m.NotePruneMaxUses != nil && *m.NotePruneMaxUses < 0 {
			badRequest(c, "memory.note_prune_max_uses must be a non-negative whole number")
			return
		}
	}
	policy := s.engine.Providers().ModelPolicy()
	err := s.engine.UpdateConfigForMode(req.Product, func(cfg *config.Config) error {
		next := *cfg
		if req.Server != nil {
			next.Server = *req.Server
		}
		if limits := req.ModelTimeouts; limits != nil {
			if limits.FirstByteTimeoutSeconds != nil {
				next.ModelTimeouts.FirstByteTimeoutSeconds = *limits.FirstByteTimeoutSeconds
			}
			if limits.StreamIdleTimeoutSeconds != nil {
				next.ModelTimeouts.StreamIdleTimeoutSeconds = *limits.StreamIdleTimeoutSeconds
			}
		}
		if req.Swarm != nil {
			next.Swarm = req.Swarm.SwarmConfig
			next.Swarm.MaxConcurrent = cfg.Swarm.MaxConcurrent
			if req.Swarm.MaxConcurrent != nil {
				next.Swarm.MaxConcurrent = *req.Swarm.MaxConcurrent
			}
			// Desktop autosave omits timeouts the user did not edit, so it
			// does not overwrite a phone save made while the sheet was open.
			next.Swarm.AgentTimeoutSeconds = cfg.Swarm.AgentTimeoutSeconds
			if req.Swarm.AgentTimeoutSeconds != nil {
				next.Swarm.AgentTimeoutSeconds = *req.Swarm.AgentTimeoutSeconds
			}
			next.Swarm.AutoTitle = cfg.Swarm.AutoTitle
			if req.Swarm.AutoTitle != nil {
				next.Swarm.AutoTitle = *req.Swarm.AutoTitle
			}
			next.Swarm.SelectionTranslation = cfg.Swarm.SelectionTranslation
			if req.Swarm.SelectionTranslation != nil {
				next.Swarm.SelectionTranslation = *req.Swarm.SelectionTranslation
			}
			next.Swarm.ComposerPredictions = cfg.Swarm.ComposerPredictions
			if req.Swarm.ComposerPredictions != nil {
				next.Swarm.ComposerPredictions = *req.Swarm.ComposerPredictions
			}
			next.Swarm.Graph = cfg.Swarm.Graph
			if req.Swarm.Graph != nil {
				next.Swarm.Graph = *req.Swarm.Graph
			}
			next.Swarm.IncrementalExecution = cfg.Swarm.IncrementalExecution
			if req.Swarm.IncrementalExecution != nil {
				next.Swarm.IncrementalExecution = *req.Swarm.IncrementalExecution
			}
			next.Swarm.DefaultReasoningEffort = cfg.Swarm.DefaultReasoningEffort
			if req.Swarm.DefaultReasoningEffort != nil {
				next.Swarm.DefaultReasoningEffort = *req.Swarm.DefaultReasoningEffort
			}
			next.Swarm.RecoverReasoningOutputLimit = cfg.Swarm.RecoverReasoningOutputLimit
			if req.Swarm.RecoverReasoningOutputLimit != nil {
				next.Swarm.RecoverReasoningOutputLimit = *req.Swarm.RecoverReasoningOutputLimit
			}
			next.Swarm.ReasoningOutputRecoveryEffort = cfg.Swarm.ReasoningOutputRecoveryEffort
			if req.Swarm.ReasoningOutputRecoveryEffort != nil {
				next.Swarm.ReasoningOutputRecoveryEffort = *req.Swarm.ReasoningOutputRecoveryEffort
			}
			next.Swarm.ScheduleAnswerCheck = cfg.Swarm.ScheduleAnswerCheck
			if req.Swarm.ScheduleAnswerCheck != nil {
				next.Swarm.ScheduleAnswerCheck = *req.Swarm.ScheduleAnswerCheck
			}
			next.Swarm.ScheduleAnswerModel = cfg.Swarm.ScheduleAnswerModel
			if req.Swarm.ScheduleAnswerModel != nil {
				next.Swarm.ScheduleAnswerModel = *req.Swarm.ScheduleAnswerModel
			}
		}
		if req.Tools != nil {
			next.Tools = req.Tools.ToolsConfig
			next.Tools.WebExecution = cfg.Tools.WebExecution
			if req.Tools.WebExecution != nil {
				next.Tools.WebExecution = *req.Tools.WebExecution
			}
		}
		if req.Memory != nil {
			next.Memory = req.Memory.apply(cfg.Memory)
		}
		if req.Personality != nil {
			next.Personality = *req.Personality
		}
		if req.Log != nil {
			next.Log = *req.Log
		}
		if req.UI != nil {
			// A language-only PUT must not reset the typeface. Blank fields
			// keep what is already stored; Normalize maps junk to defaults.
			next.UI = config.MergeUI(cfg.UI, req.UI.UIConfig)
			if req.UI.ThemeIfUnset && cfg.UI.Theme != "" {
				next.UI.Theme = cfg.UI.Theme
			}
			next.UI.WelcomeDismissed = cfg.UI.WelcomeDismissed
			if req.UI.WelcomeDismissed != nil {
				next.UI.WelcomeDismissed = *req.UI.WelcomeDismissed
			}
		}
		if req.Remote != nil {
			next.Remote = *req.Remote
			next.Remote.PeersEnabled = cfg.Remote.PeersEnabled
			next.Remote.PeerOrigin, next.Remote.PeerOwner = cfg.Remote.PeerOrigin, cfg.Remote.PeerOwner
		}
		if req.Search != nil {
			next.Search = *req.Search
		}
		if req.Clients != nil {
			next.Clients = *req.Clients
		}
		if req.Speech != nil {
			next.Speech = mergeSpeechSettings(cfg.Speech, req.Speech)
		}
		if req.Product != nil {
			next.Product.Mode = req.Product.Mode
		}
		if req.Models != nil {
			existing := map[string]config.Provider{}
			for _, p := range cfg.Models.Providers {
				existing[p.ID] = p
			}
			providers := cfg.Models.Providers
			if req.Models.Providers != nil {
				providers = make([]config.Provider, 0, len(req.Models.Providers))
			}
			for _, p := range req.Models.Providers {
				prev := existing[p.ID]
				apiMode := prev.APIMode
				if p.APIMode != nil {
					apiMode = *p.APIMode
				}
				builtinTools := prev.BuiltinTools
				if p.BuiltinTools != nil {
					builtinTools = *p.BuiltinTools
				}
				timeout := prev.TimeoutSeconds
				if p.TimeoutSeconds != nil {
					timeout = *p.TimeoutSeconds
				}
				firstByte := prev.FirstByteTimeoutSeconds
				if p.FirstByteTimeoutSeconds != nil {
					firstByte = *p.FirstByteTimeoutSeconds
				}
				key := prev.APIKey
				if p.APIKey != nil {
					key = *p.APIKey
				}
				catalog := prev.Catalog
				if p.Catalog != nil {
					catalog = *p.Catalog
				}
				window := prev.ContextWindow
				if p.ContextWindow != nil {
					window = *p.ContextWindow
				}
				modelCtx := prev.ModelContext
				if p.ModelContext != nil {
					modelCtx = *p.ModelContext
				}
				enabled := prev.Enabled
				if p.Enabled != nil {
					enabled = listedFlag(*p.Enabled)
				}
				reasoning := prev.ModelReasoningEfforts
				if strings.TrimSpace(prev.BaseURL) != strings.TrimSpace(p.BaseURL) || prev.APIKey != key || prev.APIMode != apiMode {
					reasoning = nil
				}
				providers = append(providers, config.Provider{
					APIMode:                 apiMode,
					BuiltinTools:            builtinTools,
					ID:                      p.ID,
					Label:                   p.Label,
					BaseURL:                 p.BaseURL,
					APIKey:                  key,
					Model:                   p.Model,
					Catalog:                 catalog,
					TimeoutSeconds:          timeout,
					FirstByteTimeoutSeconds: firstByte,
					ContextWindow:           window,
					ModelContext:            modelCtx,
					ModelReasoningEfforts:   reasoning,
					Enabled:                 enabled,
				})
			}
			if len(providers) == 0 {
				return errNoModelProviders
			}
			source := cfg.Models.DefaultSource
			if req.Models.DefaultSource != nil {
				source = *req.Models.DefaultSource
			}
			accountModel := cfg.Models.AccountModel
			if req.Models.AccountModel != nil {
				accountModel = *req.Models.AccountModel
			}
			presentation := cfg.Models.AccountPresentation
			if req.Models.AccountPresentation != nil {
				presentation = *req.Models.AccountPresentation
			}
			defaultProvider := req.Models.Default
			if defaultProvider == "" {
				defaultProvider = cfg.Models.Default
			}
			next.Models = config.ModelsConfig{Bindings: maps.Clone(cfg.Models.Bindings), Default: defaultProvider, DefaultSource: source, AccountModel: accountModel, AccountPresentation: presentation, Providers: providers}
			if req.Models.Bindings != nil {
				scope := policy.Scope
				if next.Product.Resolved() == config.ProductModeLocal {
					scope = config.ProductModeLocal
				}
				if scope == "" {
					return errCustomModelsDisabled
				}
				if next.Models.Bindings == nil {
					next.Models.Bindings = map[string]map[string]config.ModelRef{}
				}
				next.Models.Bindings[scope] = *req.Models.Bindings
				if next.Product.FOFA() && policy.Configurable &&
					cfg.Models.Bindings[scope]["conversation"] != next.Models.Bindings[scope]["conversation"] {
					// An explicit conversation selection replaces the legacy global pin.
					next.Models.AccountModel = ""
					next.Models.DefaultSource = config.DefaultSourceAccount
				}
			}
			if next.Product.FOFA() && !policy.Configurable && !config.SameModelSettings(cfg.Models, next.Models) {
				return errCustomModelsDisabled
			}
		}
		if err := validatePresetSettings(cfg, &next, policy); err != nil {
			return err
		}

		*cfg = next
		return nil
	})
	if errors.Is(err, errNoModelProviders) {
		badRequest(c, "at least one model provider is required")
		return
	}
	if err != nil {
		s.fail(c, err)
		return
	}
	if !req.uiOnly() {
		if s.remote != nil {
			s.remote.Reload()
		}
		if s.search != nil {
			s.search.Reload()
		}
	}
	c.JSON(http.StatusOK, gin.H{"settings": s.currentSettingsView()})
}

func (s *Server) getModels(c *gin.Context) {
	pool := s.engine.Providers()
	revision := pool.CatalogRevision()
	if !pool.IsMock() && !pool.ModelPolicy().Ready {
		c.JSON(http.StatusOK, gin.H{"models": []provider.Info{}, "default": "", "mock": false, "models_revision": revision})
		return
	}
	models := pool.List()
	if models == nil {
		models = []provider.Info{}
	}
	c.JSON(http.StatusOK, gin.H{
		"models":          models,
		"default":         pool.DefaultProviderID(),
		"mock":            pool.IsMock(),
		"models_revision": revision,
	})
}

type discoverModelsRequest struct {
	ProviderID string  `json:"provider_id"`
	BaseURL    string  `json:"base_url"`
	APIKey     *string `json:"api_key"`
}

func (s *Server) discoverModels(c *gin.Context) {
	if s.rejectCustomModels(c) {
		return
	}
	var req discoverModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
		badRequest(c, "could not read the request body: %v", err)
		return
	}
	cfg := s.engine.Config().Snapshot()
	prov := config.Provider{
		BaseURL: strings.TrimSpace(req.BaseURL),
	}
	if id := strings.TrimSpace(req.ProviderID); id != "" {
		if stored, ok := cfg.Provider(id); ok {
			prov = stored
			if req.BaseURL != "" {
				prov.BaseURL = strings.TrimSpace(req.BaseURL)
			}
		} else if prov.BaseURL == "" {
			// An id we do not know, with no URL, cannot be listed. A URL
			// still can: Settings lets you Discover on a row you have not
			// saved yet, the same way you can type a default before Save.
			badRequest(c, "unknown provider %q", id)
			return
		}
	}
	if req.APIKey != nil {
		prov.APIKey = *req.APIKey
	}
	cat, err := s.engine.Providers().Discover(c.Request.Context(), prov)
	if err != nil {
		s.fail(c, err)
		return
	}
	windows := cat.Windows
	if windows == nil {
		windows = map[string]int{}
	}
	c.JSON(http.StatusOK, gin.H{"models": cat.Names, "context_windows": windows})
}

func (s *Server) getTools(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"catalog": tools.Catalog(),
		"enabled": tools.Enabled(s.engine.Config().Snapshot().Tools),
	})
}

// getTrace is the one-shot troubleshooting view: paste a turn id and get its
// whole timeline plus every model call it made.
func (s *Server) getTrace(c *gin.Context) {
	turnID := c.Param("turn")
	turn, err := s.engine.Store().GetTurn(turnID)
	if err != nil {
		s.fail(c, err)
		return
	}
	events, err := s.engine.Store().ListTurnEvents(turnID)
	if err != nil {
		s.fail(c, err)
		return
	}
	calls, err := s.engine.Store().ListLLMCalls(turnID)
	if err != nil {
		s.fail(c, err)
		return
	}
	body := gin.H{"turn": turn, "events": events, "llm_calls": calls}
	if turn.GraphTools {
		// Tool results the graph was never told about: the measure of how much
		// of the run the graph actually reflects.
		unrecorded, err := s.engine.Store().GraphUnrecorded(c.Request.Context(), turn.ThreadID, turnID)
		if err != nil {
			s.fail(c, err)
			return
		}
		body["graph_unrecorded"] = unrecorded
	}
	c.JSON(http.StatusOK, body)
}
