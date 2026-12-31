package provider

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/audioparams"
	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// Where a listed model comes from. The composer groups by it, and the signed-in
// account always sorts ahead of the user's own providers.
const (
	SourceAccount  = "account"
	SourceProvider = "provider"
)

// ErrAccountLoginRequired is what a conversation that picked a server model
// gets once the account is gone. The code is stable; nothing falls back to a
// provider that happens to have a model with the same name.
var ErrAccountLoginRequired = errors.New("account_login_required: sign in to the server again to use its models")
var ErrAccountModelsUnavailable = errors.New("server models are unavailable for this account")

// AccountSource is the model catalog of the signed-in server account, held
// only in memory. It is never written to config.yaml, and the credential it
// carries exists only so this package can call the server: no accessor hands
// it out, and every printable form hides it.
type AccountSource struct {
	audio        map[string]audioparams.Descriptor
	negotiated   bool
	capabilities *SourceCapabilities
	catalogGroup string
	id           string
	label        string
	baseURL      string
	token        string
	owner        string
	names        []string
	windows      map[string]int
	types        map[string]string
	reasoning    map[string][]string
	// profiled replaces the catalog with one official alias. The fields below
	// are empty for an ordinary catalog.
	profiled    bool
	profile     accountProfile
	roles       []AccountRole
	unavailable bool
	managed     bool
	defaults    map[string]string

	discoveryInterrupted bool
}

// SetCatalogGroup marks an independently authorized catalog before publication.
// It is display metadata; it grants no access and never changes routing.
func (s *AccountSource) SetCatalogGroup(group string) { s.catalogGroup = group }

// AccountRole is a read-only server switch. ID is the model name a FOFA
// client sends. Label is display-only.
type AccountRole struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Label   string `json:"label"`
}

// accountProfile is the memory-only official agreement. Instruction is never
// copied into a log line or a settings payload.
type accountProfile struct {
	label       string
	instruction string
	tools       []string
	restrict    bool
	window      int
}

// ModelKinds counts the server's classification. Empty type is unclassified.
// EmbeddingModels keeps those names in catalog order for the embedding picker.
type ModelKinds struct {
	Chat                int      `json:"chat"`
	Embedding           int      `json:"embedding"`
	OCR                 int      `json:"ocr"`
	Decisions           int      `json:"decisions"`
	Transcription       int      `json:"transcription"`
	Speech              int      `json:"speech"`
	Realtime            int      `json:"realtime,omitempty"`
	Image               int      `json:"image"`
	Other               int      `json:"other"`
	Unclassified        int      `json:"unclassified"`
	EmbeddingModels     []string `json:"embedding_models,omitempty"`
	TranscriptionModels []string `json:"transcription_models,omitempty"`
	SpeechModels        []string `json:"speech_models,omitempty"`
	OCRModels           []string `json:"ocr_models,omitempty"`
	ImageModels         []string `json:"image_models,omitempty"`
	RealtimeModels      []string `json:"realtime_models,omitempty"`
}

// NewAccountSource builds the projection of one account catalog. The id must
// use the reserved prefix so it can never collide with a configured provider.
func NewAccountSource(id, label, baseURL, token string, cat Catalog) (*AccountSource, error) {
	id, baseURL, token = strings.TrimSpace(id), strings.TrimSpace(baseURL), strings.TrimSpace(token)
	switch {
	case !strings.HasPrefix(id, config.AccountSourcePrefix):
		return nil, errors.New("provider: an account source id must use the reserved prefix")
	case baseURL == "":
		return nil, errors.New("provider: an account source needs its endpoint")
	case token == "":
		return nil, errors.New("provider: an account source needs its credential")
	case len(cat.Names) == 0:
		return nil, errors.New("provider: an account source needs at least one model")
	}
	windows := make(map[string]int, len(cat.Windows))
	for name, n := range cat.Windows {
		windows[name] = n
	}
	types := make(map[string]string, len(cat.Types))
	for _, name := range cat.Names {
		if kind := strings.TrimSpace(cat.Types[name]); kind != "" {
			types[name] = kind
		}
	}
	reasoning := make(map[string][]string, len(cat.ReasoningEfforts))
	for _, name := range cat.Names {
		if efforts := cat.ReasoningEfforts[name]; efforts != nil {
			reasoning[name] = config.KnownReasoningEfforts(efforts)
		}
	}
	return &AccountSource{
		id: id, label: strings.TrimSpace(label), baseURL: baseURL, token: token,
		names: append([]string(nil), cat.Names...), windows: windows, types: types, reasoning: reasoning,
	}, nil
}

// NewUnavailableAccountSource retains validated bootstrap policy independently
// of the catalog. The caller has already checked its origin and source identity;
// this projection cannot issue account model calls and contains no model names.
func NewUnavailableAccountSource(id, label, baseURL, token string, configurable bool) *AccountSource {
	return &AccountSource{id: id, label: label, baseURL: baseURL, token: token, managed: !configurable, unavailable: true}
}

// ID is the provider id conversations store for this source.
func (s *AccountSource) ID() string { return s.id }

// SetConversationReasoningEfforts attaches managed bootstrap metadata to the
// fixed wire model. Call it before publishing the source.
func (s *AccountSource) SetConversationReasoningEfforts(efforts []string) {
	if efforts == nil {
		return
	}
	if name := s.provider("").Model; name != "" {
		s.reasoning[name] = config.KnownReasoningEfforts(efforts)
	}
}

// CopyForCatalogConnection retains only this credential's still-authorized
// connection. The copy lets refresh set publication metadata without mutating
// the source concurrently used by existing model handles.
func (s *AccountSource) CopyForCatalogConnection(id, baseURL, token string) *AccountSource {
	if s == nil || s.id != id || s.baseURL != baseURL || s.token != token {
		return nil
	}
	copy := *s
	return &copy
}

// ModelCount includes non-chat models, just like the fetched catalog count.
func (s *AccountSource) ModelCount() int { return len(s.names) }

// String and GoString use value receivers so that a dereferenced copy, which
// fmt would otherwise print field by field, hides the credential as well.
func (s AccountSource) String() string {
	return fmt.Sprintf("account source %s (%d models)", s.id, len(s.names))
}

func (s AccountSource) GoString() string { return s.String() }

// provider is the runtime provider record. Its APIKey is the account
// credential and stays in Go: Provider.APIKey is not serialized.
// conversationalNames is what a new chat can start on: chat, plus rows the
// server never classified. preferred selects one of those names when it is
// still in the list; otherwise the first one remains the default.
// SetRoles records the server's fixed roles. A non-empty list replaces the
// conversation catalog with the conversation role.
func (s *AccountSource) SetRoles(roles []AccountRole) {
	if s == nil {
		return
	}
	s.roles = append([]AccountRole(nil), roles...)
	s.managed = len(roles) > 0
}

// Roles is a copy of the server role list. Nil means this server has no roles.
func (s *AccountSource) Roles() []AccountRole {
	if s == nil || len(s.roles) == 0 {
		return nil
	}
	return append([]AccountRole(nil), s.roles...)
}

// Role reports whether this source is in role mode and whether that role is on.
func (s *AccountSource) Role(id string) (enabled, configured bool) {
	if s != nil && s.negotiated && !s.allowsRole(id) {
		return false, true
	}
	if s == nil || len(s.roles) == 0 {
		return false, false
	}
	for _, role := range s.roles {
		if role.ID == id {
			return role.Enabled, true
		}
	}
	return false, true
}

func (s *AccountSource) conversationalNames() []string {
	if name := s.defaults["conversation"]; s.managed && name != "" {
		return []string{name}
	}
	if len(s.roles) > 0 {
		if enabled, _ := s.Role("conversation"); enabled {
			return []string{"conversation"}
		}
		return nil
	}
	if s.managed {
		if name := s.defaults["conversation"]; name != "" {
			return []string{name}
		}
		return nil
	}
	// A third-party catalog lists functional bindings, even when several use
	// the chat protocol. Only its conversation binding is a model choice.
	conversation := s.defaults["conversation"]
	if conversation == "" {
		conversation = "conversation"
	}
	out := make([]string, 0, len(s.names))
	for _, name := range s.names {
		if s.catalogGroup == "third_party" && name != conversation {
			continue
		}
		if conversationalModelType(s.types[name]) {
			out = append(out, name)
		}
	}
	return out
}

func chooseName(names []string, preferred string) string {
	preferred = strings.TrimSpace(preferred)
	for _, name := range names {
		if name == preferred {
			return name
		}
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// Kinds is the classification the settings screens count and filter on.
func (s *AccountSource) Kinds() ModelKinds {
	var kinds ModelKinds
	for _, name := range s.names {
		switch strings.TrimSpace(s.types[name]) {
		case "":
			kinds.Unclassified++
		case "chat":
			kinds.Chat++
		case "embedding":
			kinds.Embedding++
			kinds.EmbeddingModels = append(kinds.EmbeddingModels, name)
		case "ocr":
			kinds.OCR++
			kinds.OCRModels = append(kinds.OCRModels, name)
		case "decisions":
			kinds.Decisions++
		case "transcription":
			kinds.Transcription++
			kinds.TranscriptionModels = append(kinds.TranscriptionModels, name)
		case "speech":
			kinds.Speech++
			kinds.SpeechModels = append(kinds.SpeechModels, name)
		case "realtime":
			kinds.Realtime++
			kinds.RealtimeModels = append(kinds.RealtimeModels, name)
		case "image":
			kinds.Image++
			kinds.ImageModels = append(kinds.ImageModels, name)
		default:
			kinds.Other++
		}
	}
	return kinds
}

func (s *AccountSource) provider(preferred string) config.Provider {
	if s.profiled {
		windows := map[string]int{}
		if s.profile.window > 0 {
			windows[config.OfficialModelAlias] = s.profile.window
		}
		return config.Provider{
			APIMode: s.chatAPI("conversation"), ID: s.id, Label: s.profile.label, BaseURL: s.baseURL, APIKey: s.token,
			Model: config.OfficialModelAlias, Catalog: []string{config.OfficialModelAlias},
			ContextWindow: s.profile.window, ModelContext: windows, ModelReasoningEfforts: s.reasoning,
		}
	}
	names := s.conversationalNames()
	windows := make(map[string]int, len(names))
	for _, name := range names {
		if n := s.windows[name]; n > 0 {
			windows[name] = n
		}
	}
	if s.negotiated && !s.capabilities.Allows("conversation") {
		preferred = ""
	}
	if s.negotiated && s.capabilities != nil && !s.capabilities.Capabilities["conversation"].Configurable {
		preferred = ""
	}
	model := strings.TrimSpace(preferred)
	if model == "" {
		model = chooseName(names, s.defaults["conversation"])
	}
	return config.Provider{
		APIMode: s.chatAPI("conversation"), ID: s.id, Label: s.label, BaseURL: s.baseURL, APIKey: s.token,
		Model: model, Catalog: names, ModelContext: windows, ModelReasoningEfforts: s.reasoning,
	}
}

// ConversationDefault is the model an unpinned conversation on id uses.
// followsSetting is false only for an account catalog whose saved account
// model is empty: name is then the current first conversation model, and the
// caller remembers it instead of reading the catalog again on the next send.
func (p *Pool) ConversationDefault(id string) (name string, followsSetting bool, ok bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = p.DefaultProviderID()
	}
	if ref, exists := p.ModelPolicy().Bindings["conversation"]; exists && ref.ProviderID == id {
		return ref.Model, true, true
	}
	if p.localExecution() {
		if src := p.accountForExecution(id); src != nil && src.negotiated {
			name, follows := src.localConversationDefault()
			return name, follows, name != ""
		}
	}
	if src := p.activeAccount(); src != nil && id == src.ID() {
		if src.profiled {
			return config.OfficialModelAlias, true, true
		}
		if name := src.defaults["conversation"]; name != "" && p.accountModel() == "" {
			return name, true, true
		}
		if preferred := p.accountModel(); preferred != "" {
			return preferred, true, true
		}
		return chooseName(src.conversationalNames(), ""), false, true
	}
	prov, err := p.Resolve(id)
	if err != nil {
		return "", false, false
	}
	return strings.TrimSpace(prov.Model), true, true
}

// ParseCatalog reads an OpenAI-compatible model list body.
func ParseCatalog(raw []byte) (Catalog, error) { return parseModelCatalog(raw) }

// rows lists the conversation models. A saved preferred name stays the default
// after it leaves the catalog, as a not-ready row, so the composer does not
// paint a different model as selected. An empty preferred marks the current
// first conversation name, and that mark does not follow a setting.
func (s *AccountSource) rows(isDefault bool, preferred string) []Info {
	if !s.allowsRole("conversation") {
		return nil
	}
	if s.profiled {
		row := s.profileRow(isDefault)
		row.Capabilities = cloneCapabilities(s.capabilities)
		return []Info{row}
	}
	names := s.conversationalNames()
	preferred = strings.TrimSpace(preferred)
	follows := preferred != ""
	chosen := preferred
	chosenReady := false
	if !follows {
		chosen = chooseName(names, "")
		chosenReady = chosen != ""
	} else {
		for _, name := range names {
			if name == preferred {
				chosenReady = true
				break
			}
		}
	}
	out := make([]Info, 0, len(names)+1)
	for _, name := range names {
		label := name
		for _, role := range s.roles {
			if role.ID == name && role.Enabled && role.Label != "" {
				label = role.Label
				break
			}
		}
		out = append(out, Info{
			Capabilities: cloneCapabilities(s.capabilities), ID: ChoiceID(s.id, name), ProviderID: s.id, ProviderLabel: s.label,
			Label: label, Model: name, Ready: true,
			Default:               isDefault && name == chosen,
			DefaultFollowsSetting: isDefault && follows && name == chosen,
			ContextWindow:         s.windows[name], Source: SourceAccount, CatalogGroup: s.catalogGroup,
			ReasoningEfforts: publishedReasoningEfforts(s.reasoning[name]),
		})
	}
	if isDefault && follows && chosen != "" && !chosenReady {
		out = append(out, Info{
			Capabilities: cloneCapabilities(s.capabilities), ID: ChoiceID(s.id, chosen), ProviderID: s.id, ProviderLabel: s.label,
			Label: chosen, Model: chosen, Ready: false, Default: true, DefaultFollowsSetting: true,
			Source: SourceAccount, CatalogGroup: s.catalogGroup,
		})
	}
	return out
}

// SetAccountSource publishes the signed-in account's models, or clears them
// with nil. Cached clients are dropped so a replaced credential is never used
// again. A scripted pool ignores it: offline runs never reach a network.
func (p *Pool) SetAccountSource(src *AccountSource) {
	if p.mock {
		return
	}
	if src == nil && p.localAccounts.Load() != nil {
		p.localAccounts.Store(nil)
		p.Invalidate()
	}
	if prev := p.account.Load(); prev.equal(src) {
		return
	}
	p.account.Store(src)
	p.Invalidate()
}

// AccountSourceID is the id of the published account source, empty when
// signed out.
func (p *Pool) AccountSourceID() string {
	if src := p.activeAccount(); src != nil && !src.unavailable {
		return src.ID()
	}
	return ""
}

// AccountRole reports the signed-in source's role when providerID is that source.
func (p *Pool) AccountRole(providerID, role string) (enabled, configured bool) {
	src := p.activeAccount()
	if src == nil || src.ID() != strings.TrimSpace(providerID) {
		return false, false
	}
	return src.Role(role)
}

// AccountEmbedding resolves the functional binding or preset for library search.
// If neither configures the role, search can consult its legacy settings.
func (p *Pool) AccountEmbedding() (providerID, model string, enabled, configured bool) {
	ref, configured := p.RoleSelection("embedding", "", "")
	return ref.ProviderID, ref.Model, ref.Model != "", configured
}

// DefaultProviderID is the route for conversations without a stored choice.
func (p *Pool) DefaultProviderID() string {
	m := p.cfg.ModelsSnapshot()
	policy := p.ModelPolicy()
	if ref, ok := policy.Bindings["conversation"]; ok && !hiddenPersonalProvider(m, ref.ProviderID) {
		return ref.ProviderID
	}
	personal := m.Default
	if hiddenPersonalProvider(m, personal) {
		personal = ""
	}
	if policy.Mode == "local" {
		if personal == "" || m.DefaultSource != config.DefaultSourceProvider {
			if src := p.localConversationSource(); src != nil {
				return src.ID()
			}
		}
	} else if src := p.activeAccount(); src != nil {
		if src.managed || (personal == "" || m.DefaultSource != config.DefaultSourceProvider) && len(src.conversationalNames()) > 0 {
			return src.ID()
		}
	}
	return personal
}

func hiddenPersonalProvider(m config.ModelsConfig, id string) bool {
	return slices.ContainsFunc(m.Providers, func(p config.Provider) bool {
		return p.ID == id && !p.Listed()
	})
}

func (s *AccountSource) canStartConversation() bool {
	return !s.unavailable && s.allowsRole("conversation") && len(s.conversationalNames()) > 0
}

// OfficialOnly reports that a published profile currently hides every other
// model. Sends use the official alias and the stored provider is left as it is.
func (p *Pool) OfficialOnly() bool {
	if p == nil || p.cfg == nil {
		return false
	}
	src := p.activeAccount()
	return src != nil && src.managed
}

// equal reports whether two projections would behave identically. A periodic
// refresh that finds nothing new must not drop the shared client every time.
func (s *AccountSource) equal(o *AccountSource) bool {
	if s == nil || o == nil {
		return s == o
	}
	if s.catalogGroup != o.catalogGroup || !reflect.DeepEqual(s.audio, o.audio) || !maps.EqualFunc(s.reasoning, o.reasoning, slices.Equal[[]string]) {
		return false
	}
	if s.negotiated != o.negotiated || s.discoveryInterrupted != o.discoveryInterrupted || !reflect.DeepEqual(s.capabilities, o.capabilities) {
		return false
	}
	if s.unavailable != o.unavailable || s.managed != o.managed || !maps.Equal(s.defaults, o.defaults) || s.owner != o.owner || s.id != o.id || s.label != o.label || s.baseURL != o.baseURL || s.token != o.token || len(s.names) != len(o.names) || len(s.windows) != len(o.windows) || len(s.types) != len(o.types) || !s.sameProfile(o) {
		return false
	}
	for i, name := range s.names {
		if o.names[i] != name {
			return false
		}
	}
	for name, n := range s.windows {
		if o.windows[name] != n {
			return false
		}
	}
	for name, kind := range s.types {
		if o.types[name] != kind {
			return false
		}
	}
	if len(s.roles) != len(o.roles) {
		return false
	}
	for i, role := range s.roles {
		if o.roles[i] != role {
			return false
		}
	}
	return true
}
