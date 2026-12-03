package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/panelplugins/easm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

func TestStartupUpgradesSavedEASMPanelAndKeepsItsHistory(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg, err := config.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	legacy, current, err := easm.PanelDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	thread := store.Thread{Title: "saved asset portrait"}
	if err := db.CreateThread(&thread); err != nil {
		t.Fatal(err)
	}
	turn := store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := db.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	source := taskpanel.Source{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "collection"}
	old, err := db.OpenTaskPanel(ctx, legacy, source)
	if err != nil {
		t.Fatal(err)
	}
	oldUpdate := taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: old.ID,
		OperationID: "old-query", BaseRevision: old.Revision, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/query","value":"saved-query"}]`)}
	receipt, err := db.PublishTaskPanel(ctx, source, oldUpdate)
	if err != nil {
		t.Fatal(err)
	}
	newUpdate := taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: old.ID,
		OperationID: "cloud-results", BaseRevision: receipt.Revision, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/clouds","value":[]}]`)}
	if _, err := db.PublishTaskPanel(ctx, source, newUpdate); !errors.Is(err, taskpanel.ErrInvalid) {
		t.Fatalf("legacy publication error = %v", err)
	}
	cursor, err := db.TaskPanelCursor(ctx, thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	// This database predates definition history.
	for _, column := range []string{"previous_definition_json", "definition_revision", "definition_history_json"} {
		if err := db.DB().Exec("ALTER TABLE task_panel_rows DROP COLUMN " + column).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := New(Options{DataDir: dataDir, Mock: true, NoAssets: true, DeferRestore: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(ctx) })
	upgraded, changes, err := a.Store.TaskPanelReadForTransfer(ctx, thread.ID, old.ID, &receipt.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if upgraded.ID != old.ID || !taskpanel.DefinitionsMatch(upgraded.Definition, current) ||
		upgraded.Revision != receipt.Revision+1 || !bytes.Equal(upgraded.State, receipt.State) ||
		upgraded.Source != receipt.Source || changes != nil {
		t.Fatalf("startup transfer = plugin %q, revision %d, state %s, source %+v, patch %+v",
			upgraded.PluginVersion, upgraded.Revision, upgraded.State, upgraded.Source, changes)
	}
	list, after, err := a.Store.SnapshotTaskPanels(ctx, thread.ID)
	if err != nil || len(list) != 1 || list[0].Revision != upgraded.Revision || after != cursor {
		t.Fatalf("snapshot count = %d, cursor = %d, want %d, error = %v", len(list), after, cursor, err)
	}

	duplicate, err := a.Store.PublishTaskPanel(ctx, source, oldUpdate)
	if err != nil || duplicate.Revision != receipt.Revision || !bytes.Equal(duplicate.State, receipt.State) ||
		!taskpanel.DefinitionsMatch(duplicate.Definition, legacy) {
		t.Fatalf("legacy duplicate = version %q, revision %d, state %s, error %v",
			duplicate.PluginVersion, duplicate.Revision, duplicate.State, err)
	}
	if _, err := a.Store.PublishTaskPanel(ctx, source, newUpdate); !errors.Is(err, taskpanel.ErrConflict) {
		t.Fatalf("old revision error = %v", err)
	}
	newUpdate.BaseRevision = upgraded.Revision
	produced, err := a.Store.PublishTaskPanel(ctx, source, newUpdate)
	if err != nil || produced.PluginVersion != current.Version || !bytes.Contains(produced.State, []byte(`"clouds":[]`)) {
		t.Fatalf("new collection = version %q, state %s, error %v", produced.PluginVersion, produced.State, err)
	}
}

// A database written by the release that published v2 must also reach the
// current contract at startup, not only the oldest one.
func TestStartupUpgradesASavedV2EASMPanel(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg, err := config.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	published, err := easm.PanelVersions()
	if err != nil {
		t.Fatal(err)
	}
	previous, current := published[1], published[len(published)-1]
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	thread := store.Thread{Title: "saved v2 portrait"}
	if err := db.CreateThread(&thread); err != nil {
		t.Fatal(err)
	}
	turn := store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := db.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	source := taskpanel.Source{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "collection"}
	panel, err := db.OpenTaskPanel(ctx, previous, source)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := db.PublishTaskPanel(ctx, source, taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: panel.ID,
		OperationID: "v2-query", BaseRevision: panel.Revision, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/query","value":"saved-query"}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := New(Options{DataDir: dataDir, Mock: true, NoAssets: true, DeferRestore: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(ctx) })
	upgraded, err := a.Store.TaskPanel(ctx, thread.ID, panel.ID)
	if err != nil || !taskpanel.DefinitionsMatch(upgraded.Definition, current) || upgraded.Revision != receipt.Revision+1 ||
		!bytes.Equal(upgraded.State, receipt.State) {
		t.Fatalf("v2 startup upgrade = plugin %q, revision %d, state %s, error %v",
			upgraded.PluginVersion, upgraded.Revision, upgraded.State, err)
	}
	if previous.Version != "2" || current.Version != "3" {
		t.Fatal("fixture must exercise the v2 to v3 upgrade")
	}
}

func TestStartupKeepsOriginalReceiptsAfterSequentialEASMUpgrades(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg, err := config.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	published, err := easm.PanelVersions()
	if err != nil {
		t.Fatal(err)
	}
	v1, v2, v3 := published[0], published[1], published[len(published)-1]
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	thread := store.Thread{Title: "saved portrait across two upgrades"}
	if err := db.CreateThread(&thread); err != nil {
		t.Fatal(err)
	}
	turn := store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := db.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	source := taskpanel.Source{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "collection"}
	panel, err := db.OpenTaskPanel(ctx, v1, source)
	if err != nil {
		t.Fatal(err)
	}
	query := taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: panel.ID, OperationID: "query", BaseRevision: panel.Revision, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/query","value":"saved-query"}]`)}
	first, err := db.PublishTaskPanel(ctx, source, query)
	if err != nil {
		t.Fatal(err)
	}
	// This is the upgrade performed before the v2 host exposes its database.
	if err := db.UpgradeTaskPanelDefinition(ctx, v1, v2); err != nil {
		t.Fatal(err)
	}
	clouds := taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: panel.ID, OperationID: "clouds", BaseRevision: first.Revision + 1, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/clouds","value":[]}]`)}
	second, err := db.PublishTaskPanel(ctx, source, clouds)
	if err != nil {
		t.Fatal(err)
	}
	// The v2 database only knows the previous definition slot.
	if err := db.DB().Exec("ALTER TABLE task_panel_rows DROP COLUMN definition_history_json").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := New(Options{DataDir: dataDir, Mock: true, NoAssets: true, DeferRestore: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(ctx) })
	upgraded, err := a.Store.TaskPanel(ctx, thread.ID, panel.ID)
	if err != nil || !taskpanel.DefinitionsMatch(upgraded.Definition, v3) ||
		upgraded.Revision != second.Revision+1 || !bytes.Equal(upgraded.State, second.State) {
		t.Fatalf("current version = %q, revision = %d, state = %s, error = %v", upgraded.PluginVersion, upgraded.Revision, upgraded.State, err)
	}
	relations := taskpanel.Update{ProtocolVersion: taskpanel.ProtocolVersion, PanelID: panel.ID, OperationID: "relations", BaseRevision: upgraded.Revision, Kind: "patch",
		Operations: json.RawMessage(`[{"op":"add","path":"/relations","value":[]}]`)}
	third, err := a.Store.PublishTaskPanel(ctx, source, relations)
	if err != nil {
		t.Fatal(err)
	}
	for _, replay := range []struct {
		update  taskpanel.Update
		receipt taskpanel.Panel
	}{{query, first}, {clouds, second}, {relations, third}} {
		got, err := a.Store.PublishTaskPanel(ctx, source, replay.update)
		want := replay.receipt
		if err != nil || got.Revision != want.Revision || got.Source != want.Source || !bytes.Equal(got.State, want.State) ||
			!taskpanel.DefinitionsMatch(got.Definition, want.Definition) {
			t.Fatalf("retry %q returned version %q, want %q, revision %d, state %s, error %v",
				replay.update.OperationID, got.PluginVersion, want.PluginVersion, got.Revision, got.State, err)
		}
	}
}
