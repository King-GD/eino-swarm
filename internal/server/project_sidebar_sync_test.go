package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
)

func TestPhoneProjectSaveChangesDesktopSidebarRevision(t *testing.T) {
	h := newHarness(t)
	revision := func() string {
		t.Helper()
		meta := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
		rev, _ := meta["projects_revision"].(string)
		return rev
	}
	phone := func(op, id, patch string) remote.Response {
		t.Helper()
		return remote.Handle(h.app.Engine, config.RemoteConfig{}, remote.Request{
			ID: "phone-project", Op: op, ProjectID: id, ProjectPatch: json.RawMessage(patch),
		}, "relay", "phone-project-sidebar")
	}
	before := revision()
	created := phone(remote.OpProjectCreate, "", `{"name":"Incoming project"}`)
	if !created.OK || len(created.Projects) != 1 {
		t.Fatalf("phone create: %+v", created)
	}
	afterCreate := revision()
	if before == "" || afterCreate == "" || afterCreate == before {
		t.Fatalf("desktop did not see a new revision after phone create: %q -> %q", before, afterCreate)
	}
	id := created.Projects[0].ID
	updated := phone(remote.OpProjectUpdate, id, `{"name":"Updated project"}`)
	if !updated.OK {
		t.Fatalf("phone update: %+v", updated)
	}
	afterUpdate := revision()
	if afterUpdate == afterCreate {
		t.Fatal("desktop did not see a new revision after phone update")
	}
	if bad := phone(remote.OpProjectUpdate, id, `{"name":" "}`); bad.OK || revision() != afterUpdate {
		t.Fatalf("refused phone update changed the desktop revision: %+v", bad)
	}
	listed := h.json(http.MethodGet, "/api/projects", nil, http.StatusOK)["projects"].([]any)
	if len(listed) != 1 {
		t.Fatalf("desktop projects: %+v", listed)
	}
	row := listed[0].(map[string]any)
	if row["id"] != id || row["name"] != "Updated project" {
		t.Fatalf("desktop did not list the same project: %+v", row)
	}
}
