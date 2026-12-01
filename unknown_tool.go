package swarm

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
)

type remoteToolRouteKey struct{}

type unknownToolPayload struct {
	OK         bool   `json:"ok"`
	Code       string `json:"code"`
	Tool       string `json:"tool"`
	Error      string `json:"error"`
	CallTool   string `json:"call_tool,omitempty"`
	RemoteName string `json:"remote_name,omitempty"`
}

const (
	unknownToolCode = "tool_not_registered"

	unknownToolError = "This name is not a function in the current tool list. Call only functions provided for this request."

	unknownRemoteError = "This name is not a function in the current tool list. It is a remote MCP tool. Call the call_tool function and pass this exact name in its name argument."

	unknownSharedRemoteError = "This name is not a function in the current tool list. It is a remote MCP tool listed by more than one server. Use that server's call_tool proxy and pass this exact name in its name argument."
)

// WithRemoteToolRoutes records remote catalog names that are not functions in
// this request. A call to one of those names tells the model which call_tool
// proxy must receive it. An empty proxy means the name is listed by more than
// one server, so the result does not choose one.
func WithRemoteToolRoutes(ctx context.Context, routes map[string]string) context.Context {
	if ctx == nil || len(routes) == 0 {
		return ctx
	}
	cloned := make(map[string]string, len(routes))
	for name, call := range routes {
		if name == "" {
			continue
		}
		cloned[name] = call
	}
	if len(cloned) == 0 {
		return ctx
	}
	return context.WithValue(ctx, remoteToolRouteKey{}, cloned)
}

func copyRemoteToolRoutes(parent, detached context.Context) context.Context {
	if parent == nil {
		return detached
	}
	routes, _ := parent.Value(remoteToolRouteKey{}).(map[string]string)
	return WithRemoteToolRoutes(detached, routes)
}

// RegisteredToolsNode executes one model's tools. A name outside that list
// becomes a tool result; it does not fail the agent or cancel the other calls
// in the same reply. Tools that expose NameAliases keep those spellings as
// dispatch aliases without advertising a second schema.
func RegisteredToolsNode(tools []tool.BaseTool, sequential bool) compose.ToolsNodeConfig {
	cfg := compose.ToolsNodeConfig{
		Tools:               tools,
		ExecuteSequentially: sequential,
		UnknownToolsHandler: unknownToolResult,
	}
	if aliases := collectToolAliases(tools); len(aliases) > 0 {
		cfg.ToolAliases = aliases
	}
	return cfg
}

type toolNameAliaser interface {
	NameAliases() []string
}

func collectToolAliases(tools []tool.BaseTool) map[string]compose.ToolAliasConfig {
	if len(tools) == 0 {
		return nil
	}
	canonical := make(map[string]struct{}, len(tools))
	type pending struct {
		name    string
		aliases []string
	}
	var wanted []pending
	for _, item := range tools {
		name := toolName(item)
		if name == "" {
			continue
		}
		canonical[name] = struct{}{}
		aliased, ok := item.(toolNameAliaser)
		if !ok {
			continue
		}
		names := uniqueAliasNames(aliased.NameAliases())
		if len(names) == 0 {
			continue
		}
		wanted = append(wanted, pending{name: name, aliases: names})
	}
	if len(wanted) == 0 {
		return nil
	}
	claimed := maps.Clone(canonical)
	out := make(map[string]compose.ToolAliasConfig, len(wanted))
	for _, item := range wanted {
		kept := make([]string, 0, len(item.aliases))
		for _, alias := range item.aliases {
			if _, taken := claimed[alias]; taken {
				continue
			}
			claimed[alias] = struct{}{}
			kept = append(kept, alias)
		}
		if len(kept) == 0 {
			continue
		}
		out[item.name] = compose.ToolAliasConfig{NameAliases: kept}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func uniqueAliasNames(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func unknownToolResult(ctx context.Context, name, _ string) (string, error) {
	payload := unknownToolPayload{OK: false, Code: unknownToolCode, Tool: name, Error: unknownToolError}
	if ctx != nil {
		if routes, _ := ctx.Value(remoteToolRouteKey{}).(map[string]string); routes != nil {
			if call, ok := routes[name]; ok {
				payload.RemoteName = name
				payload.Error = unknownSharedRemoteError
				if call != "" {
					payload.CallTool = call
					payload.Error = unknownRemoteError
				}
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return `{"ok":false,"code":"tool_not_registered","error":"This name is not a function in the current tool list. Call only functions provided for this request."}`, nil
	}
	return string(body), nil
}
