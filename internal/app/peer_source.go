package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
	"github.com/LubyRuffy/eino-swarm/internal/peerresource"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func desktopPeerSource(resources *peerresource.Service, files *peerfiles.Service) desktoppair.Handler {
	return func(ctx context.Context, source, op string, payload json.RawMessage) (any, error) {
		switch op {
		case "task_context", "projects", "tasks", "history":
			value, err := resources.Handle(ctx, source, op, payload)
			switch {
			case errors.Is(err, peerresource.ErrBadRequest):
				err = &desktoppair.Error{Kind: "bad_request", Message: "Invalid project or task request"}
			case errors.Is(err, store.ErrNotFound):
				err = &desktoppair.Error{Kind: "not_found", Message: "The requested project or task was not found on the source desktop"}
			case errors.Is(err, peerresource.ErrAmbiguousTaskContext):
				err = &desktoppair.Error{Kind: "conflict", Message: "More than one project or task has that name. Ask which one to use."}
			}
			return value, err
		case "files", "file_open", "file_chunk", "file_release":
			if op == "files" || op == "file_open" {
				var ref peerfiles.Ref
				if json.Unmarshal(payload, &ref) != nil || !takeoverFileScope(ref.Scope) {
					return nil, &desktoppair.Error{Kind: "bad_request", Message: "Choose the source task or project file scope"}
				}
			}
			value, _, err := files.Handle(ctx, source, op, payload)
			return value, err
		default:
			return nil, &desktoppair.Error{Kind: "unsupported", Message: "Desktop task sources support project, history and file reads"}
		}
	}
}
