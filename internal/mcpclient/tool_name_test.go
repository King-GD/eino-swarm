package mcpclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A model that keeps the hash identity but restores the full remote spelling
// must still reach the mounted MCP tool. Truncating the registered wire name
// is a length rule, not a second identity.
func TestDirectToolNameKeepsIssueHashAndExposesFullSpellingAlias(t *testing.T) {
	const (
		server = "demo"
		remote = "get_document_metadata"
		want   = "mcp_demo_get_document_metad_8f1404a1a776"
		alias  = "mcp_demo_get_document_metadata_8f1404a1a776"
	)
	if got := DirectToolName(server, remote); got != want {
		t.Fatalf("registered wire name = %q, want %q", got, want)
	}
	aliases := DirectToolAliases(server, remote)
	if len(aliases) != 1 || aliases[0] != alias {
		t.Fatalf("aliases = %v, want [%q]", aliases, alias)
	}
	if len(DirectToolAliases(server, "short_tool")) != 0 {
		t.Fatalf("short remote invented aliases: %v", DirectToolAliases(server, "short_tool"))
	}
}

func TestLongServerIDExposesUntruncatedProxyAliases(t *testing.T) {
	server := strings.Repeat("s", 24)
	list, call := ProxyNames(server)
	if !strings.Contains(list, "_"+strings.Repeat("s", 18)+"_") {
		t.Fatalf("list proxy did not truncate the server id: %s", list)
	}
	aliases := append(ProxyNameAliases(server, "list_tools"), ProxyNameAliases(server, "call_tool")...)
	if len(aliases) == 0 {
		t.Fatal("long server id produced no proxy aliases")
	}
	for _, alias := range aliases {
		if alias == list || alias == call {
			t.Fatalf("alias duplicated the registered name: %s", alias)
		}
		if !strings.HasPrefix(alias, "mcp_") || !strings.Contains(alias, server) {
			t.Fatalf("alias lost the full server spelling: %s", alias)
		}
	}
}

func TestFullSpellingAliasDispatchesDirectMCPCall(t *testing.T) {
	const remote = "get_document_metadata"
	const body = "document-metadata-ok"
	var calls atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "demo", Version: "test"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        remote,
		Description: "Return fixed metadata",
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		calls.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body}}}, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(httpServer.Close)

	cfg := config.MCPServer{ID: "demo", Name: "Demo", Transport: "streamable_http", URL: httpServer.URL, Enabled: true, TimeoutSeconds: 2}
	manager := NewManager()
	t.Cleanup(manager.Close)
	catalog, err := manager.Inspect(t.Context(), cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mount, skipped := PrepareDirect(cfg, catalog, true, nil)
	if len(mount) != 1 || len(skipped) != 0 {
		t.Fatalf("prepare mount=%d skipped=%v", len(mount), skipped)
	}
	tools, names := manager.DirectTools(cfg, t.TempDir(), 4000, mount)
	registered := DirectToolName(cfg.ID, remote)
	alias := DirectToolAliases(cfg.ID, remote)[0]
	if len(tools) != 1 || names[0] != registered {
		t.Fatalf("direct tools names=%v registered=%s", names, registered)
	}
	info, err := tools[0].Info(t.Context())
	if err != nil || info.Name != registered {
		t.Fatalf("advertised name = %v %v, want %s", info, err, registered)
	}

	node, err := compose.NewToolNode(t.Context(), &compose.ToolsNodeConfig{
		Tools:       tools,
		ToolAliases: ToolAliasConfigs(tools),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{registered, alias} {
		out := invokeDiagnosticTool(t, t.Context(), node, "call-"+name, name, `{}`)
		if !strings.Contains(out, body) {
			t.Fatalf("%s did not reach MCP: %s", name, out)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("MCP calls = %d, want 2", calls.Load())
	}
	if !manager.ToolOffered([]config.MCPServer{cfg}, alias) {
		t.Fatal("alias was not offered while the server stayed enabled")
	}
	cfg.Enabled = false
	if manager.ToolOffered([]config.MCPServer{cfg}, alias) {
		t.Fatal("disabled server still offered the full-spelling alias")
	}
	cfg.Enabled = true
	cfg.DisabledTools = []string{remote}
	if manager.ToolOffered([]config.MCPServer{cfg}, alias) {
		t.Fatal("switched-off remote still offered the full-spelling alias")
	}
}

func TestWrongHashAliasDoesNotResolve(t *testing.T) {
	registered := DirectToolName("demo", "get_document_metadata")
	aliases := DirectToolAliases("demo", "get_document_metadata")
	if len(aliases) != 1 {
		t.Fatalf("aliases = %v", aliases)
	}
	tampered := aliases[0][:len(aliases[0])-1] + "0"
	if tampered == registered || tampered == aliases[0] {
		t.Fatal("tampered name collided with a real identity")
	}
	if ResolveRegisteredName(registered, aliases, tampered) != "" {
		t.Fatalf("wrong hash resolved to %q", ResolveRegisteredName(registered, aliases, tampered))
	}
	if ResolveRegisteredName(registered, aliases, aliases[0]) != registered {
		t.Fatalf("full spelling did not resolve to %s", registered)
	}
	if ResolveRegisteredName(registered, aliases, registered) != registered {
		t.Fatal("registered name did not resolve to itself")
	}
}

func TestToolAliasConfigsSkipConflictingCanonicalNames(t *testing.T) {
	long := &directTool{
		holder:    &sessionHolder{server: config.MCPServer{ID: "demo"}},
		remote:    ToolDescriptor{Name: "get_document_metadata", OriginalName: "get_document_metadata"},
		modelName: DirectToolName("demo", "get_document_metadata"),
	}
	conflictName := DirectToolAliases("demo", "get_document_metadata")[0]
	conflict := &namedStub{name: conflictName}
	aliases := ToolAliasConfigs([]tool.BaseTool{nil, long, conflict, &namedStub{}})
	if _, ok := aliases[long.modelName]; ok {
		t.Fatalf("conflicting alias was registered: %#v", aliases)
	}
	if ToolAliasConfigs(nil) != nil || ToolAliasConfigs([]tool.BaseTool{&namedStub{name: "plain"}}) != nil {
		t.Fatal("empty aliases invented a config")
	}
}

func TestProxyAliasesFollowServerEnablement(t *testing.T) {
	server := config.MCPServer{ID: strings.Repeat("s", 24), Enabled: true}
	list, call := ProxyNames(server.ID)
	listAlias := ProxyNameAliases(server.ID, "list_tools")[0]
	callAlias := ProxyNameAliases(server.ID, "call_tool")[0]
	for _, name := range []string{list, call, listAlias, callAlias} {
		if !ProxyOffered([]config.MCPServer{server}, name) {
			t.Fatalf("enabled server refused %s", name)
		}
	}
	server.Enabled = false
	for _, name := range []string{list, call, listAlias, callAlias} {
		if ProxyOffered([]config.MCPServer{server}, name) {
			t.Fatalf("disabled server still offered %s", name)
		}
	}
	if !ProxyOffered([]config.MCPServer{server}, "unrelated_tool") {
		t.Fatal("unrelated names must stay offered")
	}
	proxy := &externalTool{holder: &sessionHolder{server: server}, list: true}
	if got := proxy.NameAliases(); len(got) == 0 || got[0] != listAlias {
		t.Fatalf("list proxy aliases = %v, want %q", got, listAlias)
	}
	callProxy := &externalTool{holder: &sessionHolder{server: server}}
	if got := callProxy.NameAliases(); len(got) == 0 || got[0] != callAlias {
		t.Fatalf("call proxy aliases = %v, want %q", got, callAlias)
	}
}

func TestToolAliasConfigsIgnoresBrokenInfoAndEmptyAliases(t *testing.T) {
	long := &directTool{
		holder: &sessionHolder{server: config.MCPServer{ID: "demo"}},
		remote: ToolDescriptor{
			OriginalName: "get_document_metadata",
			InputSchema:  map[string]any{"type": "object"},
		},
		modelName: DirectToolName("demo", "get_document_metadata"),
	}
	aliases := ToolAliasConfigs([]tool.BaseTool{
		&errInfoTool{},
		&aliasStub{namedStub: namedStub{name: "plain"}, aliases: []string{"", "plain"}},
		long,
	})
	if len(aliases) != 1 || len(aliases[long.modelName].NameAliases) == 0 {
		t.Fatalf("aliases = %#v", aliases)
	}
}

func TestRememberDirectSkipsOccupiedAliasKeys(t *testing.T) {
	m := NewManager()
	t.Cleanup(m.Close)
	occupied := DirectToolAliases("demo", "get_document_metadata")[0]
	m.rememberDirect(occupied, directBinding{ServerID: "other", Remote: "short"})
	m.rememberDirect("", directBinding{ServerID: "demo", Remote: "get_document_metadata"})
	m.rememberDirect(DirectToolName("demo", "get_document_metadata"), directBinding{ServerID: "demo", Remote: "get_document_metadata"})
	binding, ok := m.lookupDirect(occupied)
	if !ok || binding.ServerID != "other" || binding.Remote != "short" {
		t.Fatalf("occupied alias was overwritten: %+v %v", binding, ok)
	}
	var absent *Manager
	absent.rememberDirect("x", directBinding{ServerID: "x", Remote: "y"})
}

func TestWireNameHelpersCoverEdgeCases(t *testing.T) {
	if sanitize("a b/c") != "a_b_c" {
		t.Fatalf("sanitize = %q", sanitize("a b/c"))
	}
	if ResolveRegisteredName("", nil, "x") != "" || ResolveRegisteredName("a", nil, "") != "" {
		t.Fatal("blank resolve invented a name")
	}
	if uniqueNonEmpty([]string{"", "a", "a", "b"})[0] != "a" || len(uniqueNonEmpty(nil)) != 0 {
		t.Fatalf("uniqueNonEmpty = %v", uniqueNonEmpty([]string{"", "a", "a", "b"}))
	}
	var absent *directTool
	if absent.remoteName() != "" || len(absent.NameAliases()) != 0 {
		t.Fatal("nil direct tool invented identity")
	}
	onlyName := &directTool{holder: &sessionHolder{server: config.MCPServer{ID: "demo"}}, remote: ToolDescriptor{Name: "get_document_metadata"}}
	if onlyName.remoteName() != "get_document_metadata" || len(onlyName.NameAliases()) != 1 {
		t.Fatalf("original-less remote = %q aliases=%v", onlyName.remoteName(), onlyName.NameAliases())
	}
	var missing *externalTool
	if missing.proxyRemote() != "call_tool" || len(missing.NameAliases()) != 0 {
		t.Fatal("nil proxy invented aliases")
	}
}

type namedStub struct{ name string }

func (t *namedStub) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: t.name}, nil
}

func (t *namedStub) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return "", nil
}

type aliasStub struct {
	namedStub
	aliases []string
}

func (t *aliasStub) NameAliases() []string { return append([]string(nil), t.aliases...) }

type errInfoTool struct{}

func (errInfoTool) Info(context.Context) (*schema.ToolInfo, error) {
	return nil, context.Canceled
}

func (errInfoTool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return "", nil
}
