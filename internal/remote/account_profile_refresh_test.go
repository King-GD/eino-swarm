package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProfileChecksKeepValidExtensionsAndExactLimits(t *testing.T) {
	label := strings.Repeat("界", accountMaxLabelLen)
	guidance := strings.Repeat("é", accountProfileInstructionLimit/2)
	raw := []byte(`{"Label":"` + label + `","instruction":"` + guidance + `","context_window":1,"new":{"tools":null}}`)
	p, err := parseAccountProfile(raw)
	if err != nil || p == nil || p.Label != label || p.Instruction != guidance || p.ContextWindow != 1 || p.RestrictTools {
		t.Fatalf("lost valid policy at the limit: %v", err)
	}
	for _, bad := range []string{`{"label":"a","context_window":"1"}`, `{"label":"a","context_window":1.5}`, `{"label":"a","tools":[],"TOOLſ":[]}`} {
		if _, err := parseAccountProfile([]byte(bad)); err == nil {
			t.Errorf("invalid field accepted: %s", bad)
		}
	}
	for _, bad := range []string{`{"a":`, `{`, `[]`, `{"data":null}`} {
		if uniqueAccountFields([]byte(bad), []string{"data"}, []string{"models"}) {
			t.Errorf("invalid envelope accepted: %s", bad)
		}
	}
}

func TestUnsafeProfileRefreshWithdrawsThePreviousPolicyBeforeCatalogDiscovery(t *testing.T) {
	const profile = `"profile":{"label":"visible","tools":[]},`
	for name, rewrite := range map[string]func(string) string{
		"duplicate data":   func(raw string) string { return strings.Replace(raw, `"data":{`, `"data":{},"Data":{`, 1) },
		"duplicate models": func(raw string) string { return strings.Replace(raw, `"models":{`, `"models":{},"models":{`, 1) },
		"duplicate configurable": func(raw string) string {
			return strings.Replace(raw, profile, profile+`"configurable":false,"configurable":true,`, 1)
		},
		"duplicate profile": func(raw string) string { return strings.Replace(raw, profile, profile+`"PROFILE":null,`, 1) },
		"duplicate tools": func(raw string) string {
			return strings.Replace(raw, `"tools":[]`, `"tools":[],"\u0074ools":["read"]`, 1)
		},
		"duplicate instruction": func(raw string) string {
			return strings.Replace(raw, `"tools":[]`, `"tools":[],"instruction":"x","Instruction":"y"`, 1)
		},
		"raw label": func(raw string) string { return strings.Replace(raw, "visible", strings.Repeat("a", 64)+" ", 1) },
		"raw instruction": func(raw string) string {
			return strings.Replace(raw, `"tools":[]`, `"instruction":"`+strings.Repeat(" ", accountProfileInstructionLimit)+`x"`, 1)
		},
		"null window":  func(raw string) string { return strings.Replace(raw, `"tools":[]`, `"context_window":null`, 1) },
		"invalid UTF8": func(raw string) string { return strings.Replace(raw, "visible", "broken\xff", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			// The shared gateway re-encodes JSON to add capabilities.
			// Send the original bytes, preserving conflicting keys and invalid UTF-8.
			g := &accountGateway{t: t}
			var calls, catalog atomic.Int32
			g.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != desktopModelsPrefix+"bootstrap" {
					catalog.Add(1)
					w.WriteHeader(http.StatusForbidden)
					return
				}
				rec := httptest.NewRecorder()
				g.writeBootstrap(rec, "http://"+r.Host, true)
				raw := strings.Replace(rec.Body.String(), `"models":{`, `"models":{`+profile, 1)
				if calls.Add(1) > 1 {
					raw = rewrite(raw)
				}
				_, _ = w.Write([]byte(raw))
			}))
			t.Cleanup(g.server.Close)
			am, pool, _ := accountModelsFixture(t, g)
			if st := am.Refresh(context.Background()); st.State != AccountReady || st.Profile == nil || !st.Profile.RestrictTools {
				t.Fatalf("missing initial policy: %+v", st)
			}
			st := am.Refresh(context.Background())
			if st.State != AccountUnavailable || st.Reason != AccountReasonUnsafe || st.Profile != nil || pool.AccountSourceID() != "" || catalog.Load() != 0 {
				t.Fatalf("ambiguous policy published or triggered discovery: state=%s reason=%s profile=%t source=%t catalog=%d", st.State, st.Reason, st.Profile != nil, pool.AccountSourceID() != "", catalog.Load())
			}
		})
	}
}
