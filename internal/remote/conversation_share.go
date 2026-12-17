package remote

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
)

// Share errors are independent of the model catalog. Never forward Gateway
// errors, a request URL, the Host credential or a private response body.
var (
	ErrShareLogin       = errors.New("sign in to the gateway to manage shared links")
	ErrShareChanged     = errors.New("the sharing account changed")
	ErrShareUnsupported = errors.New("this gateway does not offer conversation sharing")
	ErrShareUnavailable = errors.New("the sharing service is unavailable")
	ErrShareUncertain   = errors.New("link creation could not be confirmed, check active links")
	ErrShareLimit       = errors.New("the active link limit has been reached")
	ErrShareSize        = errors.New("select fewer messages to share")
	ErrShareRequest     = errors.New("invalid sharing request")
)

var (
	shareID    = regexp.MustCompile(`^[a-f0-9]{32}$`)
	shareToken = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)
	shareHTTP  = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

// ShareSummary provides the management ID and dates, never the read token.
type ShareSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ShareList binds a management view to the account the person reviewed.
type ShareList struct {
	Origin      string         `json:"origin"`
	Account     string         `json:"account"`
	Username    string         `json:"username"`
	DisplayName string         `json:"display_name,omitempty"`
	Shares      []ShareSummary `json:"shares"`
}

// SharedLink is returned only on successful explicit publication.
type SharedLink struct {
	ShareSummary
	URL string `json:"url"`
}

// shareAccount is not an authentication credential. It fences a stale
// confirmation after logout, re-login or a change of Gateway origin.
func shareAccount(cfg *config.Config) (config.RemoteCredential, string, error) {
	saved := cfg.Snapshot()
	cred, err := saved.ReadRemoteCredential()
	origin, originErr := config.RemoteOrigin(saved.Remote.HubURL)
	if err != nil || originErr != nil || saved.Remote.AuthMode != config.RemoteAuthAccount || !cred.Authorized || cred.Origin != origin || cred.UserID == "" || cred.HostID == "" || cred.Token == "" {
		return config.RemoteCredential{}, "", ErrShareLogin
	}
	h := hmac.New(sha256.New, []byte(cred.Token))
	h.Write([]byte("conversation-share-v1\x00" + origin + "\x00" + cred.UserID + "\x00" + cred.HostID))
	return cred, hex.EncodeToString(h.Sum(nil)), nil
}

func discoverSharing(ctx context.Context, cred config.RemoteCredential) error {
	var bootstrap struct {
		Data struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			HostID       string `json:"host_id"`
			Capabilities string `json:"capabilities_url"`
		} `json:"data"`
	}
	if err := shareCall(ctx, cred, http.MethodGet, desktopModelsPrefix+"bootstrap", nil, http.StatusOK, &bootstrap); err != nil {
		return err
	}
	if bootstrap.Data.User.ID != cred.UserID || bootstrap.Data.HostID != cred.HostID {
		return ErrShareChanged
	}
	if bootstrap.Data.Capabilities != cred.Origin+config.GatewayCapabilitiesPath {
		return ErrShareUnsupported
	}
	var caps struct {
		Data struct {
			Version int `json:"version"`
			Sharing struct {
				Version int    `json:"version"`
				Manage  string `json:"manage_path"`
				Viewer  string `json:"viewer_path"`
			} `json:"conversation_sharing"`
		} `json:"data"`
	}
	if err := shareCall(ctx, cred, http.MethodGet, config.GatewayCapabilitiesPath, nil, http.StatusOK, &caps); err != nil {
		return err
	}
	feature := caps.Data.Sharing
	if caps.Data.Version != 1 || feature.Version != 1 || feature.Manage != config.GatewaySharesPath || feature.Viewer != config.GatewayShareViewerPath {
		return ErrShareUnsupported
	}
	return nil
}

// Ignore optional extension fields while rejecting duplicate or case-aliased
// security decisions, including nested account IDs and link credentials.
func uniqueShareFields(raw []byte, path, method string) bool {
	root := []string{"data"}
	switch path {
	case desktopModelsPrefix + "bootstrap":
		return uniqueAccountFields(raw, root, []string{"user", "host_id", "capabilities_url"}) &&
			uniqueAccountFields(raw, root, []string{"user"}, []string{"id"})
	case config.GatewayCapabilitiesPath:
		return uniqueAccountFields(raw, root, []string{"version", "conversation_sharing"}) &&
			uniqueAccountFields(raw, root, []string{"conversation_sharing"}, []string{"version", "manage_path", "viewer_path"})
	}
	fields := []string{"id", "title", "created_at", "expires_at", "token"}
	if method == http.MethodPost {
		return uniqueAccountFields(raw, root, fields)
	}
	var list struct {
		Data []json.RawMessage `json:"data"`
	}
	if !uniqueAccountFields(raw, root) || json.Unmarshal(raw, &list) != nil {
		return false
	}
	for _, item := range list.Data {
		if !uniqueAccountFields(item, fields) {
			return false
		}
	}
	return true
}

func shareCall(ctx context.Context, cred config.RemoteCredential, method, path string, body []byte, want int, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, cred.Origin+path, bytes.NewReader(body))
	if err != nil {
		return ErrShareUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	failure := ErrShareUnavailable
	if method == http.MethodPost {
		failure = ErrShareUncertain
	}
	resp, err := shareHTTP.Do(req)
	if err != nil {
		return failure
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return ErrShareLogin
		case http.StatusNotFound:
			if method == http.MethodDelete {
				return ErrShareUnavailable
			}
			return ErrShareUnsupported
		case http.StatusConflict:
			return ErrShareLimit
		case http.StatusRequestEntityTooLarge:
			return ErrShareSize
		case http.StatusTooManyRequests:
			return ErrShareUnavailable
		default:
			return failure
		}
	}
	if result == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, accountResponseLimit+1))
	if err != nil || len(raw) > accountResponseLimit || !uniqueShareFields(raw, path, method) || json.Unmarshal(raw, result) != nil {
		return failure
	}
	return nil
}

// No request carries a conversation until discovery is complete and the
// currently authorized device still matches the UI's account binding.
func manageShares(ctx context.Context, cfg *config.Config, account, method, suffix string, body []byte, want int, result any) (ShareList, error) {
	cred, key, err := shareAccount(cfg)
	if err != nil {
		return ShareList{}, err
	}
	if method != http.MethodGet && account != key {
		return ShareList{}, ErrShareChanged
	}
	ctx, cancel := context.WithTimeout(ctx, accountRequestTimeout)
	defer cancel()
	if err := discoverSharing(ctx, cred); err != nil {
		return ShareList{}, err
	}
	if _, current, err := shareAccount(cfg); err != nil || current != key {
		return ShareList{}, ErrShareChanged
	}
	if err := shareCall(ctx, cred, method, config.GatewaySharesPath+suffix, body, want, result); err != nil {
		return ShareList{}, err
	}
	if _, current, err := shareAccount(cfg); err != nil || current != key {
		if method == http.MethodPost {
			return ShareList{}, ErrShareUncertain
		}
		return ShareList{}, ErrShareChanged
	}
	return ShareList{Account: key, Origin: cred.Origin, Username: cred.Username, DisplayName: cred.DisplayName}, nil
}

func (s ShareSummary) valid() bool {
	return shareID.MatchString(s.ID) && !s.CreatedAt.IsZero() && s.ExpiresAt.After(s.CreatedAt)
}

// ConversationShares gets the current account's owner-only revocation list.
func ConversationShares(ctx context.Context, cfg *config.Config) (ShareList, error) {
	var response struct {
		Data []ShareSummary `json:"data"`
	}
	list, err := manageShares(ctx, cfg, "", http.MethodGet, "", nil, http.StatusOK, &response)
	if err != nil {
		return ShareList{}, err
	}
	if response.Data == nil {
		return ShareList{}, ErrShareUnavailable
	}
	for _, item := range response.Data {
		if !item.valid() {
			return ShareList{}, ErrShareUnavailable
		}
	}
	list.Shares = response.Data
	return list, nil
}

// ShareConversation sends only the projected, reviewed snapshot and builds
// the link locally. The Gateway cannot redirect a credential or choose a URL.
func ShareConversation(ctx context.Context, cfg *config.Config, account string, days int, confirmed bool, doc conversationdoc.Document) (SharedLink, error) {
	if !confirmed || account == "" || (days != 1 && days != 7 && days != 30) || len(doc.Messages) == 0 {
		return SharedLink{}, ErrShareRequest
	}
	body, err := json.Marshal(struct {
		conversationdoc.Document
		Confirmed bool `json:"confirmed"`
		Days      int  `json:"expires_in_days"`
	}{doc, confirmed, days})
	if err != nil || len(body) > 2<<20 || len(doc.Messages) > 10000 || len(doc.Title) > 1024 {
		return SharedLink{}, ErrShareSize
	}
	var response struct {
		Data struct {
			ShareSummary
			Token string `json:"token"`
		} `json:"data"`
	}
	owner, err := manageShares(ctx, cfg, account, http.MethodPost, "", body, http.StatusCreated, &response)
	if err != nil {
		return SharedLink{}, err
	}
	item := response.Data
	if !item.valid() || item.Title != doc.Title || !shareToken.MatchString(item.Token) || item.Token == item.ID || item.ExpiresAt.Sub(item.CreatedAt) != time.Duration(days)*24*time.Hour {
		return SharedLink{}, ErrShareUncertain
	}
	return SharedLink{ShareSummary: item.ShareSummary, URL: owner.Origin + config.GatewayShareViewerPath + "#" + item.Token}, nil
}

// RevokeConversationShare names a management grant, never a public credential.
func RevokeConversationShare(ctx context.Context, cfg *config.Config, account, id string) error {
	if account == "" || !shareID.MatchString(id) {
		return ErrShareRequest
	}
	_, err := manageShares(ctx, cfg, account, http.MethodDelete, "/"+id, nil, http.StatusNoContent, nil)
	return err
}
