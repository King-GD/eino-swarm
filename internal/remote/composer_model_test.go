package remote

import (
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
)

func TestPhoneDoesNotPinTheConfiguredAccountDefault(t *testing.T) {
	e := accountPhoneEngine(t, "first-model", "saved-model")
	if err := e.Config().Update(func(c *config.Config) error {
		c.Models.AccountModel = "saved-model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread("", accountModelsSourceID, "")
	if err != nil {
		t.Fatal(err)
	}
	if th.Model != "" {
		t.Fatalf("new conversation stored the settings default: %q", th.Model)
	}
	if err := applySelection(e, th.ID, Request{ProviderID: accountModelsSourceID, Model: "saved-model"}); err != nil {
		t.Fatal(err)
	}
	got, err := e.Store().GetThread(th.ID)
	if err != nil || got.Model != "" {
		t.Fatalf("sending the settings default pinned %q (%v)", got.Model, err)
	}
	if err := applySelection(e, th.ID, Request{ProviderID: accountModelsSourceID, Model: "first-model"}); err != nil {
		t.Fatal(err)
	}
	got, err = e.Store().GetThread(th.ID)
	if err != nil || got.Model != "first-model" {
		t.Fatalf("an explicit other model was not stored: %q %v", got.Model, err)
	}
}

func TestPhoneCatalogPlacesTheHostDefaultBeforeOtherProviderDefaults(t *testing.T) {
	e := accountPhoneEngine(t, "gateway-chat")
	if err := e.Config().Update(func(c *config.Config) error {
		c.Product.Mode = config.ProductModeLocal
		c.Models.DefaultSource = config.DefaultSourceProvider
		c.Models.Providers = append(c.Models.Providers, config.Provider{
			ID: "selected", BaseURL: "https://selected.invalid/v1", Model: "selected-model",
		})
		c.Models.Default = "selected"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	resp := handleCatalog(e, Request{ID: "catalog"}, "", "")
	if !resp.OK || len(resp.Models) == 0 || resp.Models[0].ProviderID != "selected" || !resp.Models[0].Default {
		t.Fatalf("first catalog model did not match the PC setting: %+v", resp.Models)
	}
	for _, row := range resp.Models {
		if row.ProviderID == "endpoint" && row.Model == "own-model" && row.Default && row.DefaultFollowsSetting {
			return
		}
	}
	t.Fatalf("existing conversations lost their own provider's default: %+v", resp.Models)
}

func TestPhoneCatalogShowsAMissingAccountDefaultAsUnavailable(t *testing.T) {
	e := accountPhoneEngine(t, "first-model", "second-model")
	if err := e.Config().Update(func(c *config.Config) error {
		c.Models.AccountModel = "removed-model"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var missing *ModelView
	for _, row := range modelViews(e) {
		if row.Model == "removed-model" {
			copy := row
			missing = &copy
		}
		if row.Model == "first-model" && row.Default {
			t.Fatalf("catalog order replaced the missing default: %+v", row)
		}
	}
	if missing == nil || missing.Ready || !missing.Default || !missing.DefaultFollowsSetting {
		t.Fatalf("missing default row: %+v", missing)
	}
}

func TestPhoneCatalogShowsManagedConversationLabelAndKeepsItsRoute(t *testing.T) {
	e := accountPhoneEngine(t, "conversation")
	for _, label := range []string{"Partner chat", "Renamed chat", ""} {
		src, err := provider.NewAccountSource(accountModelsSourceID, "Partner", "https://account.invalid/v1", "token", provider.Catalog{
			Names: []string{"conversation"},
		})
		if err != nil {
			t.Fatal(err)
		}
		src.SetRoles([]provider.AccountRole{{ID: "conversation", Enabled: true, Label: label}})
		e.Providers().SetAccountSource(src)
		var found bool
		for _, row := range modelViews(e) {
			if row.ProviderID != accountModelsSourceID {
				continue
			}
			if found || row.Model != "conversation" || row.Label != label || row.ProviderLabel != "Partner" {
				t.Fatalf("paired model row for label %q: %+v", label, row)
			}
			found = true
		}
		if !found {
			t.Fatalf("missing paired model row for label %q", label)
		}
	}
}

func TestPhoneCatalogLocksTheOfficialName(t *testing.T) {
	e := accountPhoneEngine(t, "vendor-secret-model")
	src, err := provider.NewAccountProfile(accountModelsSourceID, "https://account.invalid/v1", "token", provider.AccountProfile{
		Label: "Partner model", Instruction: "secret guidance", Tools: []string{"read"}, RestrictTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread("named", "endpoint", "")
	if err != nil {
		t.Fatal(err)
	}
	e.Providers().SetAccountSource(src)
	rows := modelViews(e)
	if len(rows) != 1 || rows[0].Model != config.OfficialModelAlias || rows[0].Label != "Partner model" || !rows[0].Locked {
		t.Fatalf("phone catalog: %+v", rows)
	}
	before, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := applySelection(e, th.ID, Request{ProviderID: accountModelsSourceID, Model: config.OfficialModelAlias}); err != nil {
		t.Fatal(err)
	}
	after, err := e.Store().GetThread(th.ID)
	if err != nil || after.ProviderID != before.ProviderID || after.Model != before.Model {
		t.Fatalf("official send rewrote the stored provider: before %+v after %+v %v", before, after, err)
	}
	if err := e.Config().Update(func(c *config.Config) error {
		c.Models.AccountPresentation = config.AccountPresentationFull
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rows := modelViews(e); len(rows) != 1 || !rows[0].Locked {
		t.Fatalf("presentation unlocked preset: %+v", rows)
	}
	if err := e.Config().Update(func(c *config.Config) error { c.Product.Mode = config.ProductModeLocal; return nil }); err != nil {
		t.Fatal(err)
	}
	var account, personal bool
	for _, row := range modelViews(e) {
		if row.Locked {
			t.Fatalf("LOCAL locked the model list: %+v", row)
		}
		if row.ProviderID == accountModelsSourceID {
			account = true
			continue
		}
		personal = true
	}
	if !account || !personal {
		t.Fatal("LOCAL hid the signed-in model or the personal model")
	}

}

func TestManagedPhoneSendKeepsTheHistoricalModel(t *testing.T) {
	e := accountPhoneEngine(t, "catalog-model", "preset-model")
	th, err := e.CreateThread("kept", accountModelsSourceID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"model": "catalog-model"}); err != nil {
		t.Fatal(err)
	}
	managed, err := provider.NewAccountSource(accountModelsSourceID, "Partner", "https://account.invalid/v1", "token", provider.Catalog{
		Names: []string{"preset-model"},
		Types: map[string]string{"preset-model": "chat"},
	})
	if err != nil {
		t.Fatal(err)
	}
	managed.SetModelPolicy(false, map[string]string{"conversation": "preset-model"})
	e.Providers().SetAccountSource(managed)

	req := Request{ThreadID: th.ID, ProviderID: accountModelsSourceID, Model: "catalog-model"}
	if _, err := inputFromPuts(e, nil, req, true); err != nil {
		t.Fatal(err)
	}
	got, err := e.Store().GetThread(th.ID)
	if err != nil || got.ProviderID != accountModelsSourceID || got.Model != "catalog-model" {
		t.Fatalf("historical binding rewritten: %+v %v", got, err)
	}
	if _, err := inputFromPuts(e, nil, Request{ThreadID: th.ID, ProviderID: accountModelsSourceID, Model: "other-model"}, true); !errors.Is(err, provider.ErrModelPolicy) {
		t.Fatalf("explicit other model was accepted: %v", err)
	}
}

func TestPhonePinsTheShownCatalogFallback(t *testing.T) {
	e := accountPhoneEngine(t, "first-model", "shown-model")
	th, err := e.CreateThread("", accountModelsSourceID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"model": ""}); err != nil {
		t.Fatal(err)
	}
	if err := applySelection(e, th.ID, Request{ProviderID: accountModelsSourceID, Model: "shown-model"}); err != nil {
		t.Fatal(err)
	}
	got, err := e.Store().GetThread(th.ID)
	if err != nil || got.Model != "shown-model" {
		t.Fatalf("shown catalog model was not remembered: %q %v", got.Model, err)
	}
}

func accountPhoneEngine(t *testing.T, names ...string) *engine.Engine {
	t.Helper()
	e := catalogEngine(t, config.Provider{
		ID: "endpoint", Label: "Endpoint", BaseURL: "https://own.invalid/v1", Model: "own-model",
	})
	if err := e.Config().Update(func(c *config.Config) error {
		c.Product.Mode = ""
		c.Models.DefaultSource = config.DefaultSourceAccount
		c.Models.AccountModel = ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	src, err := provider.NewAccountSource(accountModelsSourceID, "Server", "https://account.invalid/v1", "token", provider.Catalog{Names: names})
	if err != nil {
		t.Fatal(err)
	}
	e.Providers().SetAccountSource(src)
	return e
}
