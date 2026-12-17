package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
)

const shareCaps = `{"data":{"version":1,"conversation_sharing":{"version":1,"manage_path":"/client/desktop/v1/shares","viewer_path":"/share"}}}`
const shareTestID = "1234567890abcdeffedcba0987654321"
const shareTestToken = "ZzYyXxWwVvUuTtSsRrQqPpOoNnMmLlKk"
const shareGrant = `{"id":"` + shareTestID + `","title":"ok","created_at":"2030-01-02T00:00:00Z","expires_at":"2030-01-03T00:00:00Z"}`

var shareReply = `{"data":{"token":"` + shareTestToken + `",` + shareGrant[1:] + `}`

func shareDocument() conversationdoc.Document {
	return conversationdoc.Document{Title: "ok", Messages: []conversationdoc.Message{{Role: "user", Text: "only selected input"}}}
}

func TestConversationShareUsesAccountAndFreshCapabilityForEveryAction(t *testing.T) {
	g := newAccountGateway(t)
	_, _, cfg := accountModelsFixture(t, g)
	var sends atomic.Int32
	g.extra = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+accountModelsToken {
			t.Error("not signed in")
		}
		switch r.URL.Path {
		case config.GatewayCapabilitiesPath:
			_, _ = io.WriteString(w, shareCaps)
		case config.GatewaySharesPath:
			if r.Method == "GET" {
				fmt.Fprintf(w, `{"data":[%s]}`, shareGrant)
				return true
			}
			sends.Add(1)
			input, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || string(input) != `{"title":"ok","messages":[{"role":"user","text":"only selected input"}],"confirmed":true,"expires_in_days":1}` {
				t.Error("unexpected creation request")
			}
			w.WriteHeader(201)
			_, _ = io.WriteString(w, shareReply)
		case config.GatewaySharesPath + "/" + shareTestID:
			if r.Method != "DELETE" {
				t.Error("expected a DELETE")
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected route: ", r.URL.Path)
		}
		return true
	}
	ctx := t.Context()
	list, err := ConversationShares(ctx, cfg)
	if err != nil || list.Origin != g.server.URL || list.Username != "Account" || list.DisplayName != "Account Name" || list.Account == accountModelsToken || len(list.Account) != 64 || len(list.Shares) != 1 || list.Shares[0].ID != shareTestID {
		t.Fatal("bad management response", err)
	}
	for _, a := range []struct {
		account   string
		days      int
		confirmed bool
		want      error
	}{
		{"", 1, true, ErrShareRequest}, {list.Account, 3, true, ErrShareRequest}, {list.Account, 7, false, ErrShareRequest}, {"wrong", 7, true, ErrShareChanged},
	} {
		if _, err := ShareConversation(ctx, cfg, a.account, a.days, a.confirmed, shareDocument()); !errors.Is(err, a.want) {
			t.Fatal(err)
		}
	}
	if err := RevokeConversationShare(ctx, cfg, list.Account, "../"+shareTestID); !errors.Is(err, ErrShareRequest) {
		t.Fatal(err)
	}
	if _, err := ShareConversation(ctx, cfg, list.Account, 1, true, conversationdoc.Document{}); !errors.Is(err, ErrShareRequest) {
		t.Fatal(err)
	}
	large := shareDocument()
	large.Messages[0].Text = strings.Repeat("x", 2<<20)
	if _, err := ShareConversation(ctx, cfg, list.Account, 1, true, large); !errors.Is(err, ErrShareSize) {
		t.Fatal(err)
	}
	if len(g.seen()) != 3 || sends.Load() != 0 {
		t.Fatal("invalid selection reached the gateway")
	}
	link, err := ShareConversation(ctx, cfg, list.Account, 1, true, shareDocument())
	if err != nil || link.URL != g.server.URL+"/share#"+shareTestToken || link.ID != shareTestID || sends.Load() != 1 {
		t.Fatal("bad link", err)
	}
	if err := RevokeConversationShare(ctx, cfg, list.Account, shareTestID); err != nil || len(g.seen()) != 9 {
		t.Fatal("missing revalidation", err)
	}
	signOutAccount(t, cfg)
	if _, err := ConversationShares(ctx, cfg); !errors.Is(err, ErrShareLogin) || len(g.seen()) != 9 {
		t.Fatal("signed out client still used sharing")
	}
}

func TestConversationShareRejectsMismatchedDiscoveryAndSessionChanges(t *testing.T) {
	for _, stage := range []string{"bootstrap", "redirect", "wrong user", "wrong origin", "no capability", "wrong route", "signed out before", "signed out after", "broken reply", "short token", "wrong expiry", "id as token", "duplicate token", "cancelled"} {
		t.Run(stage, func(t *testing.T) {
			g := newAccountGateway(t)
			_, _, cfg := accountModelsFixture(t, g)
			_, key, err := shareAccount(cfg)
			if err != nil {
				t.Fatal(err)
			}
			want := ErrShareUnsupported
			ctx := t.Context()
			switch stage {
			case "bootstrap":
				want = ErrShareLogin
				g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private", 401) }
			case "redirect":
				want = ErrShareUnavailable
				g.bootstrap = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/other", 307) }
			case "wrong user":
				want = ErrShareChanged
				g.bootstrap = func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"data":{"host_id":"wrong"}}`) }
			case "wrong origin":
				g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
					fmt.Fprintf(w, `{"data":{"user":{"id":"%s"},"host_id":"%s","capabilities_url":"https://other.invalid/never"}}`, strings.Repeat("2", 32), strings.Repeat("1", 32))
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				want = ErrShareUnavailable
			case "signed out before":
				want = ErrShareChanged
			case "signed out after", "broken reply", "short token", "wrong expiry", "id as token", "duplicate token":
				want = ErrShareUncertain
			}
			var posted atomic.Int32
			logout := func() {
				if err := os.Remove(filepath.Join(cfg.RemoteDir(), "host_token")); err != nil {
					t.Error(err)
				}
			}
			g.extra = func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case config.GatewayCapabilitiesPath:
					if stage == "no capability" {
						return false
					}
					if stage == "signed out before" {
						logout()
					}
					reply := shareCaps
					if stage == "wrong route" {
						reply = strings.Replace(reply, "/share\"", "https://other.invalid/never\"", 1)
					}
					_, _ = io.WriteString(w, reply)
				case config.GatewaySharesPath:
					posted.Add(1)
					reply := shareReply
					switch stage {
					case "signed out after":
						logout()
					case "broken reply":
						reply = "untrusted"
					case "short token":
						reply = strings.Replace(reply, shareTestToken, "short", 1)
					case "wrong expiry":
						reply = strings.Replace(reply, "2030-01-03", "2030-01-04", 1)
					case "id as token":
						reply = strings.Replace(reply, shareTestToken, shareTestID, 1)
					case "duplicate token":
						reply = strings.Replace(reply, `"token":`, `"token":"unsafe","token":`, 1)
					}
					w.WriteHeader(201)
					_, _ = io.WriteString(w, reply)
				default:
					t.Error("followed an unsafe redirect")
				}
				return true
			}
			link, err := ShareConversation(ctx, cfg, key, 1, true, shareDocument())
			if link.URL != "" || !errors.Is(err, want) || (posted.Load() == 1) != (want == ErrShareUncertain) {
				t.Fatalf("publish err=%v expected=%v posts=%d", err, want, posted.Load())
			}
		})
	}
}

func TestConversationShareHTTPFailuresAndInvalidLists(t *testing.T) {
	ctx := t.Context()
	for _, test := range []struct {
		code int
		want error
	}{
		{401, ErrShareLogin}, {403, ErrShareLogin}, {404, ErrShareUnsupported}, {409, ErrShareLimit}, {413, ErrShareSize}, {429, ErrShareUnavailable}, {500, ErrShareUncertain}, {307, ErrShareUncertain},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private error", test.code) }))
		err := shareCall(ctx, config.RemoteCredential{Origin: server.URL}, "POST", "/test", []byte("private"), 201, nil)
		server.Close()
		if !errors.Is(err, test.want) {
			t.Fatalf("%d %v", test.code, err)
		}
	}
	if err := shareCall(ctx, config.RemoteCredential{Origin: ":"}, "GET", "", nil, 200, nil); !errors.Is(err, ErrShareUnavailable) {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"data":null}`, `{"data":[{}]}`, `{"data":[],"Data":[]}`, strings.Repeat("x", accountResponseLimit+1)} {
		g := newAccountGateway(t)
		_, _, cfg := accountModelsFixture(t, g)
		g.extra = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == config.GatewayCapabilitiesPath {
				_, _ = io.WriteString(w, shareCaps)
			} else {
				_, _ = io.WriteString(w, body)
			}
			return true
		}
		if _, err := ConversationShares(ctx, cfg); !errors.Is(err, ErrShareUnavailable) {
			t.Error("unsafe listing", err)
		}
	}
}
