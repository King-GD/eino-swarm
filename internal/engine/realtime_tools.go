package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
	"github.com/google/jsonschema-go/jsonschema"
)

var ErrVoiceTool = errors.New("call tool unavailable")
var voiceName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

type VoiceTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	binding     [32]byte
}

// Keep the wire schema within C-040. Omit unsupported optional parameters.
// Never drop a required parameter or silently widen a constrained schema.
func voiceSchema(raw []byte) (json.RawMessage, bool) {
	var p struct {
		Type        string                     `json:"type"`
		Properties  map[string]json.RawMessage `json:"properties"`
		Required    []string                   `json:"required,omitempty"`
		Additional  bool                       `json:"additionalProperties"`
		Schema      string                     `json:"$schema,omitempty"`
		Description string                     `json:"description,omitempty"`
		Title       string                     `json:"title,omitempty"`
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || p.Type != "object" || p.Additional {
		return nil, false
	}
	if p.Properties == nil {
		p.Properties = map[string]json.RawMessage{}
	}
	p.Schema, p.Description, p.Title = "", "", ""
	for name, prop := range p.Properties {
		var field struct {
			Type        string `json:"type"`
			Description string `json:"description,omitempty"`
		}
		dec := json.NewDecoder(strings.NewReader(string(prop)))
		dec.DisallowUnknownFields()
		if !voiceName.MatchString(name) || dec.Decode(&field) != nil || len(field.Description) > 1024 || !slices.Contains([]string{"string", "number", "boolean", "integer"}, field.Type) {
			delete(p.Properties, name)
		}
	}
	if len(p.Properties) > 32 {
		return nil, false
	}
	seen := map[string]bool{}
	for _, key := range p.Required {
		if p.Properties[key] == nil || seen[key] {
			return nil, false
		}
		seen[key] = true
	}
	out, err := json.Marshal(p)
	return out, err == nil
}

type voiceEntry struct {
	def VoiceTool
	run tool.InvokableTool
}

func (e *Engine) voiceEntries(ctx context.Context, model, thread, project string) ([]voiceEntry, error) {
	restricted, allow, err := e.pool.RealtimeToolPolicy(model)
	if err != nil {
		return nil, ErrVoiceTool
	}
	th := &store.Thread{ProviderID: e.newConversationProvider(), ProjectID: project}
	var set *tools.Set
	if thread != "" {
		th, err = e.store.GetThreadContext(ctx, thread)
		if err != nil || th.ProjectID != project {
			return nil, ErrVoiceTool
		}
		set, err = e.conversationTools(ctx, th)
	} else {
		// Schema-only preview for a new conversation. Never execute against
		// this directory. Only a confirmed call creates its real workspace.
		set, err = tools.BuildForWebExecution(ctx, e.cfg, e.cfg.DataDir(), e.turnWebExecution(th, nil))
		if on, names := e.pool.AccountToolPolicy(th.ProviderID); on {
			set = tools.AllowWorkspace(set, names)
		}
	}
	if err != nil {
		return nil, ErrVoiceTool
	}
	if restricted {
		set = tools.AllowWorkspace(set, allow)
	}
	// History, planning, coordination and proxy tools need a real manager
	// turn. Only take workspace functions and already discovered MCP schemas.
	var entries []voiceEntry
	seen := map[string]bool{}
	size := 2
	add := func(base tool.BaseTool, origin string) {
		if len(entries) >= 16 {
			return
		}
		t, ok := base.(tool.InvokableTool)
		if !ok {
			return
		}
		info, err := base.Info(ctx)
		if err != nil || info == nil || !voiceName.MatchString(info.Name) || seen[info.Name] || !e.toolOfferAllowed(info.Name) || len(info.Desc) > 1024 {
			return
		}
		schema, err := info.ToJSONSchema()
		if err != nil || schema == nil {
			return
		}
		raw, err := json.Marshal(schema)
		if err != nil {
			return
		}
		params, ok := voiceSchema(raw)
		if !ok {
			return
		}
		def := VoiceTool{Type: "function", Name: info.Name, Description: info.Desc, Parameters: params}
		wire, err := json.Marshal(def)
		if err != nil || size+len(wire)+1 > 16384 {
			return
		}
		def.binding = sha256.Sum256(append(append(wire, raw...), origin...))
		size += len(wire) + 1
		seen[info.Name] = true
		entries = append(entries, voiceEntry{def, t})
	}
	for i, base := range set.Tools {
		if tools.KnownWorkspaceTool(set.Names[i]) {
			add(base, e.turnWebExecution(th, nil))
		}
	}
	if !restricted && e.turnMountsMCP(th) {
		cfg := e.cfg.Snapshot()
		for _, srv := range cfg.MCP.Servers {
			if !srv.Enabled || len(entries) >= 16 {
				continue
			}
			cat, ok := mcpclient.LoadCatalog(e.cfg.DataDir(), srv)
			if !ok {
				continue
			}
			prepared, _ := mcpclient.PrepareDirect(srv, cat, true, nil)
			mounted, _ := e.mcp.DirectTools(srv, set.WorkspaceDir, cfg.Tools.ToolResultLimit(), prepared)
			for _, base := range mounted {
				add(base, mcpclient.ConnectionIdentity(srv))
			}
		}
	}
	return entries, nil
}

func (e *Engine) VoiceTools(ctx context.Context, model, thread, project string) ([]VoiceTool, error) {
	entries, err := e.voiceEntries(ctx, model, thread, project)
	if err != nil {
		return nil, err
	}
	out := make([]VoiceTool, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.def)
	}
	return out, nil
}

// InvokeVoiceTool never selects a model or starts a manager turn. Rebuild
// from current permissions and compare to what was shown at call start.
func (e *Engine) InvokeVoiceTool(ctx context.Context, model, thread, project string, offered VoiceTool, args string) (string, error) {
	if thread == "" || len(args) > 4096 || ctx.Err() != nil {
		return "", ErrVoiceTool
	}
	release, err := e.beginAdmission()
	if err != nil {
		return "", ErrVoiceTool
	}
	defer release()
	entries, err := e.voiceEntries(ctx, model, thread, project)
	if err != nil {
		return "", ErrVoiceTool
	}
	for _, v := range entries {
		if v.def.Name != offered.Name || v.def.binding != offered.binding {
			continue
		}
		var schema jsonschema.Schema
		var params map[string]any
		if json.Unmarshal(v.def.Parameters, &schema) != nil || json.Unmarshal([]byte(args), &params) != nil || params == nil {
			return "", ErrVoiceTool
		}
		resolved, err := schema.Resolve(nil)
		if err != nil || resolved.Validate(params) != nil || !e.toolOfferAllowed(offered.Name) || ctx.Err() != nil {
			return "", ErrVoiceTool
		}
		result, err := v.run.InvokableRun(ctx, args)
		if err != nil {
			return "", errors.New("call tool execution failed")
		}
		return result, nil
	}
	return "", ErrVoiceTool
}
