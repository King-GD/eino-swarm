package tools

import (
	"strings"

	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/webfetch"
	"github.com/LubyRuffy/eino-tools/websearch"
)

// MutatingCatalogNames excludes every catalog tool from planning until
// reviewed for read-only use. Even capture creates directories and files.
// History and other non-catalog tools have their own admission checks.
func MutatingCatalogNames() []string {
	var names []string
	for _, item := range catalog {
		switch item.Name {
		case read.ToolName, websearch.ToolName, webfetch.ToolName:
			continue
		default:
			names = append(names, item.Name)
		}
	}
	return names
}

// AllowWorkspace keeps catalog tools named in allow and drops every other
// workspace or MCP tool already on the set. Coordination tools are added
// later, so they are not part of this cut. A name the local switches already
// removed stays removed.
func AllowWorkspace(set *Set, allow []string) *Set {
	if set == nil {
		return nil
	}
	keep := make(map[string]bool, len(allow))
	for _, name := range allow {
		keep[name] = true
	}
	out := &Set{WorkspaceDir: set.WorkspaceDir}
	for i, name := range set.Names {
		if !keep[name] || strings.HasPrefix(name, "mcp_") {
			continue
		}
		out.Names = append(out.Names, name)
		if i < len(set.Tools) {
			out.Tools = append(out.Tools, set.Tools[i])
		}
	}
	return out
}

// ExploreOnly returns a copy of set with mutating catalog tools removed.
// Read, search, and web tools stay. Nil in, nil out.
func ExploreOnly(set *Set) *Set {
	if set == nil {
		return nil
	}
	drop := map[string]bool{}
	for _, name := range MutatingCatalogNames() {
		drop[name] = true
	}
	// Planning still needs the task's input locations. The engine constructs
	// this instruction for the selected mode before filtering the tools.
	out := &Set{WorkspaceDir: set.WorkspaceDir, TaskFileInstruction: set.TaskFileInstruction}
	for i, name := range set.Names {
		// Remote annotations are hints, not proof that an external tool cannot write.
		if drop[name] || strings.HasPrefix(name, "mcp_") {
			continue
		}
		out.Names = append(out.Names, name)
		if i < len(set.Tools) {
			out.Tools = append(out.Tools, set.Tools[i])
		}
	}
	return out
}
