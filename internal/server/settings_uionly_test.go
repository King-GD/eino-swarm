package server

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestUIOnlySettingsSaveSkipsRemoteReload(t *testing.T) {
	ui := &putUISettings{UIConfig: config.UIConfig{Theme: "dark"}}
	if !(putSettingsRequest{UI: ui}).uiOnly() {
		t.Fatal("a theme toggle is chrome only and must not restart phone pairing")
	}
	if (putSettingsRequest{}).uiOnly() {
		t.Fatal("an empty save is not a chrome save")
	}
	if (putSettingsRequest{UI: ui, Remote: &config.RemoteConfig{}}).uiOnly() {
		t.Fatal("a save that carries remote must reload it")
	}
	if (putSettingsRequest{UI: ui, Search: &config.SearchConfig{}}).uiOnly() {
		t.Fatal("a save that carries search must reload it")
	}
}
