package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// RealtimeModel is an account-scoped public choice. Never pass a provider
// connection or a long-lived device token to the webview.
type RealtimeModel struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	Model        string `json:"model"`
	Configurable bool   `json:"configurable"`
}

type RealtimeTicket struct {
	Value     string `json:"value"`
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expires_at"`
}

var ErrRealtimeConnection = errors.New("provider: realtime gateway unavailable")

func validRealtimeBase(value string) *url.URL {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" {
		return nil
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil
	}
	switch strings.TrimSuffix(u.Path, "/") {
	case "/client/desktop/v1", "/client/models/v1/gateway":
		return u
	}
	return nil
}

func (p *Pool) realtimeSources() []*AccountSource {
	if p.localExecution() {
		return p.effectiveLocalAccountSources()
	}
	return []*AccountSource{p.activeAccount()}
}

func (s *AccountSource) realtimeModels() []RealtimeModel {
	if s == nil || s.unavailable || !s.negotiated || !s.capabilities.Allows("realtime") || validRealtimeBase(s.baseURL) == nil {
		return nil
	}
	editable := !s.managed && s.capabilities.Configurable && s.capabilities.Capabilities["realtime"].Configurable
	names := s.Kinds().RealtimeModels
	preferred := s.defaults["realtime"]
	if on, fixed := s.Role("realtime"); fixed {
		if !on {
			return nil
		}
		names = []string{"realtime"}
		editable = false
	} else if !editable {
		if preferred == "" {
			return nil
		}
		names = []string{preferred}
	} else if i := slices.Index(names, preferred); i > 0 {
		names[0], names[i] = names[i], names[0]
	}
	models := make([]RealtimeModel, 0, len(names))
	for _, name := range names {
		if name == "" || strings.TrimSpace(name) != name {
			continue
		}
		digest := sha256.Sum256([]byte(s.bindingScope() + "\x00" + name))
		models = append(models, RealtimeModel{ID: hex.EncodeToString(digest[:]), Source: s.label, Model: name, Configurable: editable})
	}
	return models
}

func (p *Pool) RealtimeModels() []RealtimeModel {
	choices := []RealtimeModel{}
	for _, src := range p.realtimeSources() {
		choices = append(choices, src.realtimeModels()...)
	}
	return choices
}

// RealtimeInstruction selects only the profile belonging to this call.
// An independent gateway must never receive another account's guidance.
func (p *Pool) RealtimeInstruction(id string) (string, error) {
	for _, src := range p.realtimeSources() {
		for _, model := range src.realtimeModels() {
			if model.ID == id {
				return src.Instruction(), nil
			}
		}
	}
	return "", ErrModelPolicy
}

// Re-resolve on use. The caller supplies only an opaque choice ID. Neither
// an arbitrary URL nor a chat model name can be used to redeem a device grant.
func (p *Pool) RealtimeClientSecret(ctx context.Context, id string) (RealtimeTicket, error) {
	for _, src := range p.realtimeSources() {
		for _, model := range src.realtimeModels() {
			if model.ID != id {
				continue
			}
			ticket, err := src.realtimeClientSecret(ctx, model.Model)
			if err != nil {
				return RealtimeTicket{}, err
			}
			for _, current := range p.realtimeSources() {
				if current != nil && current.token == src.token && current.baseURL == src.baseURL && slices.Contains(current.realtimeModels(), model) {
					return ticket, nil
				}
			}
			return RealtimeTicket{}, ErrModelPolicy
		}
	}
	return RealtimeTicket{}, ErrModelPolicy
}

func (s *AccountSource) realtimeClientSecret(ctx context.Context, model string) (RealtimeTicket, error) {
	u := validRealtimeBase(s.baseURL)
	if u == nil {
		return RealtimeTicket{}, ErrModelPolicy
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/realtime"
	body, err := json.Marshal(map[string]any{"session": map[string]string{"type": "realtime", "model": model}})
	if err != nil {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String()+"/client_secrets", bytes.NewReader(body))
	if err != nil {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return RealtimeTicket{}, ErrModelPolicy
	}
	if res.StatusCode != 200 {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	var result struct {
		Value     string
		ExpiresAt int64 `json:"expires_at"`
		Session   struct{ Type, Model string }
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &result) != nil || result.Session.Model != model || result.Session.Type != "realtime" || !strings.HasPrefix(result.Value, "ek_") || len(result.Value) != 67 || result.ExpiresAt <= 0 {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	if _, err := hex.DecodeString(result.Value[3:]); err != nil {
		return RealtimeTicket{}, ErrRealtimeConnection
	}
	u.Scheme = "ws" + strings.TrimPrefix(u.Scheme, "http")
	u.RawQuery = url.Values{"model": {model}}.Encode()
	return RealtimeTicket{Value: result.Value, URL: u.String(), ExpiresAt: result.ExpiresAt}, nil
}

// RealtimeToolPolicy is checked both at offer and at execution. A thread
// may be using a different source with a more permissive profile.
func (p *Pool) RealtimeToolPolicy(id string) (bool, []string, error) {
	for _, src := range p.realtimeSources() {
		for _, m := range src.realtimeModels() {
			if m.ID == id {
				restricted, names := src.ToolAllow()
				return restricted, names, nil
			}
		}
	}
	return false, nil, ErrModelPolicy
}
