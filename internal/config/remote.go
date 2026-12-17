package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	remoteDirName             = "remote"
	remoteIdentityFile        = "identity"
	remoteTokenFile           = "host_token"
	DefaultRemoteThreadLimit  = 5
	DefaultRemoteSummaryChars = 280
	DefaultRemoteOpenTurns    = 6
	DefaultRemoteEventChars   = 4000
	DefaultRemoteWatchEvents  = 80
	DefaultRemoteWatchOpen    = 24
	DefaultRemoteKeepAwake    = true
	DefaultGatewayOrigin      = "https://ai.fofa.info:2440"
	MaxRemoteDisplayName      = 40

	// Conversation sharing v1 is discovered on the account's configured
	// Gateway. Accept only the protocol routes implemented by this client.
	GatewayCapabilitiesPath = "/client/models/v1/capabilities"
	GatewaySharesPath       = "/client/desktop/v1/shares"
	GatewayShareViewerPath  = "/share"
)

// RemoteConfig is the phone-pairing channel. A blank HubURL uses the official
// gateway; Settings can override it for an independent deployment. Host Tokens
// stay in private storage and never appear in GET /api/settings.
type RemoteConfig struct {
	AuthMode string `yaml:"auth_mode" json:"auth_mode"`
	Enabled  bool   `yaml:"enabled" json:"enabled"`
	// PeersEnabled is nil for automatic admission with an authorized account.
	// An explicit false disables it. Legacy true is scoped to PeerOrigin and PeerOwner.
	PeersEnabled *bool  `yaml:"peers_enabled,omitempty" json:"-"`
	PeerOrigin   string `yaml:"peer_origin,omitempty" json:"-"`
	PeerOwner    string `yaml:"peer_owner,omitempty" json:"-"`
	HubURL       string `yaml:"hub_url" json:"hub_url"`
	// DisplayName is what a bound phone paints on its host chip.
	// Blank seeds the machine hostname; it is not a compiled label.
	DisplayName string `yaml:"display_name" json:"display_name"`
	// ThreadLimit is how many idle recents the phone lists below In
	// progress. Live rows are list.running and do not count.
	ThreadLimit  int `yaml:"thread_limit" json:"thread_limit"`
	SummaryChars int `yaml:"summary_chars" json:"summary_chars"`
	OpenTurns    int `yaml:"open_turns" json:"open_turns"`
	EventChars   int `yaml:"event_chars" json:"event_chars"`
	WatchEvents  int `yaml:"watch_events" json:"watch_events"`
	// KeepAwake holds a system sleep assertion while pairing is on. The
	// host process is the phone's only door; idle sleep slams it. Default
	// on. macOS honors this only on AC power (`caffeinate -s`).
	KeepAwake bool `yaml:"keep_awake" json:"keep_awake"`
}

// RemoteDir holds the host identity and Host Token (mode 0700 / 0600).
func (c *Config) RemoteDir() string {
	return filepath.Join(c.dataDir, remoteDirName)
}

func (c *Config) remoteIdentityPath() string {
	return filepath.Join(c.RemoteDir(), remoteIdentityFile)
}

func (c *Config) remoteTokenPath() string {
	return filepath.Join(c.RemoteDir(), remoteTokenFile)
}

func (c *Config) normalizeRemote() {
	if c.Remote.AuthMode == "" {
		c.Remote.AuthMode = RemoteAuthAccount
	}
	c.Remote.HubURL = strings.TrimSpace(c.Remote.HubURL)
	if c.Remote.HubURL == "" {
		c.Remote.HubURL = DefaultGatewayOrigin
	}
	c.Remote.DisplayName = SeedRemoteDisplayName(c.Remote.DisplayName)
	if c.Remote.ThreadLimit <= 0 {
		c.Remote.ThreadLimit = DefaultRemoteThreadLimit
	}
	if c.Remote.SummaryChars <= 0 {
		c.Remote.SummaryChars = DefaultRemoteSummaryChars
	}
	if c.Remote.OpenTurns <= 0 {
		c.Remote.OpenTurns = DefaultRemoteOpenTurns
	}
	if c.Remote.EventChars <= 0 {
		c.Remote.EventChars = DefaultRemoteEventChars
	}
	if c.Remote.WatchEvents <= 0 {
		c.Remote.WatchEvents = DefaultRemoteWatchEvents
	}
}

// WriteHostToken stores the Host Token. An empty value deletes the file.
// machineName is os.Hostname so tests can seed without touching the builder.
var machineName = os.Hostname

// SeedRemoteDisplayName keeps an explicit name, otherwise the hostname.
// A missing hostname stays blank so the phone can fall back to a fingerprint.
func SeedRemoteDisplayName(name string) string {
	name = clipRemoteDisplayName(name)
	if name != "" {
		return name
	}
	got, err := machineName()
	if err != nil {
		return ""
	}
	return clipRemoteDisplayName(got)
}

func clipRemoteDisplayName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	runes := []rune(name)
	if len(runes) > MaxRemoteDisplayName {
		return string(runes[:MaxRemoteDisplayName])
	}
	return name
}

func (c *Config) WriteHostToken(token string) error {
	if err := os.MkdirAll(c.RemoteDir(), dirPerm); err != nil {
		return err
	}
	path := c.remoteTokenPath()
	token = strings.TrimSpace(token)
	if token == "" {
		_ = os.Remove(path)
		return nil
	}
	return os.WriteFile(path, []byte(token), filePerm)
}

// HostToken reads the stored token. Missing file is empty, not an error.
func (c *Config) HostToken() (string, error) {
	if c.Remote.AuthMode == RemoteAuthAccount {
		return c.AuthorizedHostToken()
	}
	credential, err := c.ReadRemoteCredential()
	if err != nil {
		return "", err
	}
	if credential.Origin != "" {
		origin, err := RemoteOrigin(c.Remote.HubURL)
		if err != nil || origin != credential.Origin {
			return "", errors.New("remote: credential belongs to another gateway")
		}
	}
	return credential.Token, nil
}

func (c *Config) HasHostToken() bool {
	tok, err := c.HostToken()
	return err == nil && tok != ""
}

// EnsureHostToken returns the stored Host Token, minting a random one if the
// file is missing. The hub admits that token when open registration is on.
// This is not a Gateway Key and never goes in config.yaml.
func (c *Config) EnsureHostToken() (string, error) {
	if c.Remote.AuthMode == RemoteAuthAccount {
		return c.AuthorizedHostToken()
	}
	if c.Remote.AuthMode != "" && c.Remote.AuthMode != RemoteAuthIndependent {
		return "", errors.New("remote: invalid authentication mode")
	}
	tok, err := c.HostToken()
	if err != nil {
		return "", err
	}
	if tok != "" {
		return tok, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok = hex.EncodeToString(raw)
	if err := c.WriteHostToken(tok); err != nil {
		return "", err
	}
	return tok, nil
}

func (c *Config) WriteRemoteIdentity(priv []byte) error {
	if err := os.MkdirAll(c.RemoteDir(), dirPerm); err != nil {
		return err
	}
	return os.WriteFile(c.remoteIdentityPath(), priv, filePerm)
}

func (c *Config) RemoteIdentity() ([]byte, error) {
	raw, err := os.ReadFile(c.remoteIdentityPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return raw, nil
}
