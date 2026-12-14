package tools

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/screenshot"
	"github.com/LubyRuffy/eino-tools/webfetch"
	"github.com/LubyRuffy/eino-tools/websearch"
	"github.com/cloudwego/eino/components/tool"
)

// A new optional tool may have a read-like name but create local output.
// Do not use the exclusion list itself as the expected set of reads.
func TestPlanningExposesOnlyReviewedCatalogReads(t *testing.T) {
	cfg := configFor(t)
	for _, item := range Catalog() {
		if item.DefaultOff {
			cfg.Tools.Enabled = append(cfg.Tools.Enabled, item.Name)
		}
	}
	set, err := Build(t.Context(), cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{read.ToolName, webfetch.ToolName, websearch.ToolName}
	filtered := ExploreOnly(set)
	slices.Sort(filtered.Names)
	slices.Sort(allowed)
	if !slices.Equal(filtered.Names, allowed) {
		t.Fatal("planning tools", filtered.Names)
	}
}

// The real capture tool creates a directory even for a malformed region.
// Deny platform lookup and execution as well. Never access the display.
func TestPlanningCannotCreateACaptureDirectory(t *testing.T) {
	for _, planning := range []bool{false, true} {
		dir := t.TempDir()
		capture, err := screenshot.New(screenshot.Config{
			DefaultBaseDir: dir, RuntimeGOOS: "no-capture-platform",
			LookPath: func(string) (string, error) { return "", os.ErrPermission },
			CommandRunner: func(context.Context, string, ...string) error {
				t.Fatal("unexpected platform call")
				return os.ErrPermission
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		set := &Set{Names: []string{screenshot.ToolName}, Tools: []tool.BaseTool{capture}}
		if planning {
			set = ExploreOnly(set)
		}
		for _, candidate := range set.Tools {
			_, _ = candidate.(tool.InvokableTool).InvokableRun(t.Context(), `{"output_path":"probe/image.png","region":"invalid"}`)
		}
		_, err = os.Stat(filepath.Join(dir, "probe"))
		if planning && !os.IsNotExist(err) || !planning && err != nil {
			t.Fatalf("capture directory after planning=%t: %v", planning, err)
		}
	}
}
