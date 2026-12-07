package provider

import (
	"encoding/json"
	"path"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

func TestOfflineGraphFileFixtureRequiresExplicitManagerSelection(t *testing.T) {
	const selected = "selected-graph-file-fixture"
	t.Setenv("ZWAI_MOCK_GRAPH_FILE_MODEL", selected)
	pool := NewMock(configFor(t, false))

	build, err := pool.ModelBuilder(t.Context(), "", selected, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	manager := build(managerRole, managerRole)
	messages := []*schema.Message{schema.UserMessage("Provide the requested files.")}
	wantTools := [][]string{{"write"}, {"read"}, {"write", "write"}, {}}
	var scratch string
	for i, names := range wantTools {
		next, err := manager.Generate(t.Context(), messages)
		if err != nil || len(next.ToolCalls) != len(names) {
			t.Fatalf("step %d: %+v, %v", i, next, err)
		}
		for j, called := range next.ToolCalls {
			var args struct {
				File string `json:"file_path"`
			}
			if err := json.Unmarshal([]byte(called.Function.Arguments), &args); err != nil || called.Function.Name != names[j] {
				t.Fatalf("step %d: invalid file call %+v, %v", i, called, err)
			}
			switch i {
			case 0:
				scratch = args.File
			case 1:
				if args.File != scratch {
					t.Fatalf("read targeted %q, want %q", args.File, scratch)
				}
			case 2:
				if path.Dir(args.File) != path.Join("..", config.TaskResults) {
					t.Fatalf("delivery targeted %q", args.File)
				}
			}
		}
	}
	other, err := pool.ModelBuilder(t.Context(), "", "ordinary", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		name string
		role string
		want string
	}{
		{name: "ordinary manager", role: managerRole, want: "spawn_agent"},
		{name: "worker on selected model", role: "inspector", want: "write"},
	} {
		builder := other
		if m.role != managerRole {
			builder = build
		}
		first, err := builder(m.role, m.role).Generate(t.Context(), messages)
		if err != nil || len(first.ToolCalls) == 0 || first.ToolCalls[0].Function.Name != m.want {
			t.Fatalf("%s: %+v, %v", m.name, first, err)
		}
	}
}
