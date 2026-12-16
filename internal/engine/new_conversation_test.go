package engine

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestFirstSendValidatesBeforeSavingConversation(t *testing.T) {
	e := newTestEngine(t)
	id := e.Config().Models.Providers[0].ID
	e.Config().Models.Providers[0].ModelReasoningEfforts = map[string][]string{"limited": {"low"}}
	for _, pick := range []store.ComposerSelection{
		{ProviderID: id, Model: "limited", ReasoningEffort: "high"},
		{ProviderID: id, ReasoningEffort: "unknown-level"},
		{ProviderID: "missing-provider", Model: "alternate"},
	} {
		if _, err := e.CreateThreadWithSelection("", "", pick); err == nil {
			t.Fatalf("accepted %+v", pick)
		}
	}
	if rows, err := e.store.ListThreads(true, ""); err != nil || len(rows) != 0 {
		t.Fatalf("invalid draft left conversations: %v %v", rows, err)
	}
	for _, pick := range []store.ComposerSelection{
		{ProviderID: id}, {ProviderID: id, Model: "alternate"},
		{ProviderID: id, ReasoningEffort: "none"},
		{ProviderID: id, Model: "limited", ReasoningEffort: "low"},
	} {
		thread, err := e.CreateThreadWithSelection("", "", pick)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := e.store.GetThread(thread.ID)
		if err != nil || saved.Model != pick.Model || saved.ReasoningEffort != pick.ReasoningEffort || !saved.TitleAuto {
			t.Fatalf("pick=%+v saved=%+v err=%v", pick, saved, err)
		}
	}
}

func TestFirstSendRefusesAStaleCustomModelAfterManagedLogin(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	e := newAccountEngine(t, srv.URL+"/v1", "preset")
	source := accountCatalog(t, srv.URL+"/v1", "preset")
	source.SetModelPolicy(false, map[string]string{"conversation": "preset"})
	e.pool.SetAccountSource(source)
	_, err := e.CreateThreadWithSelection("", "", store.ComposerSelection{ProviderID: accountCatalogID, Model: "stale"})
	if !errors.Is(err, provider.ErrModelPolicy) {
		t.Fatalf("managed selection gave %v", err)
	}
	if rows, err := e.store.ListThreads(true, ""); err != nil || len(rows) != 0 {
		t.Fatalf("rejected draft left conversations: %v %v", rows, err)
	}
}
