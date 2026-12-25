package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

func (e *Engine) projectDescriptionTool(project *store.Project, turn *store.Turn) tool.BaseTool {
	return &jsonArgsTool{
		name: "update_project_description",
		desc: "Propose a replacement for this project's instruction only when the human asks for a durable change in this turn. " +
			"Preserve unrelated instructions. Submit empty text only for an explicit clear request. Memory and skills are separate. " +
			"A proposal does not change the instruction. Ask the user to review it in Edit project. Never approve, retry or work around review through commands, APIs, files, database edits or scheduled tasks.",
		params: map[string]*schema.ParameterInfo{
			"description": {Type: schema.String, Required: true, Desc: "Complete revised project description."},
		},
		runContext: func(ctx context.Context, args string) (string, error) {
			draft, err := parseProjectDescription(args)
			if err != nil {
				return "", err
			}
			if err := e.store.ProposeProjectInstruction(ctx, project, turn.ID, draft); err != nil {
				return "", err
			}
			e.markProjectsChanged()
			return `{"ok":true,"status":"pending_review","applied":false,"next":"The user must approve this proposal in Edit project."}`, nil
		},
	}
}

func (e *Engine) ProjectInstructionVersion(id string, revision int64) (*store.InstructionVersion, error) {
	return e.store.ProjectInstructionVersion(id, revision)
}

func parseProjectDescription(args string) (string, error) {
	invalid := errors.New("expected exactly one string field named description")
	if !utf8.ValidString(args) || !json.Valid([]byte(args)) {
		return "", invalid
	}
	decoder := json.NewDecoder(strings.NewReader(args))
	opening, _ := decoder.Token()
	key, _ := decoder.Token()
	value, _ := decoder.Token()
	description, ok := value.(string)
	if opening != json.Delim('{') || key != "description" || !ok || decoder.More() {
		return "", invalid
	}
	return strings.TrimSpace(description), nil
}
