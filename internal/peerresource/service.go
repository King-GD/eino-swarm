// Package peerresource exposes a narrow resource surface to authenticated
// desktop peers. The caller must authenticate and authorize the source.
package peerresource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// ErrBadRequest identifies malformed or unsupported resource requests.
var ErrBadRequest = errors.New("peer: invalid resource request")

const maxInboxPage = 100

// Service handles explicitly supported desktop resource operations.
type Service struct {
	engine         *engine.Engine
	store          *store.Store
	openAttachment engine.PeerAttachmentOpener
}

// New constructs the resource service for one engine.
func New(eng *engine.Engine) *Service {
	return &Service{engine: eng, store: eng.Store()}
}

// SetAttachmentOpener binds the completed transfer resolver before service use.
func (s *Service) SetAttachmentOpener(open engine.PeerAttachmentOpener) {
	s.openAttachment = open
}

// Handle dispatches an operation for the authenticated source device.
func (s *Service) Handle(ctx context.Context, sourceDevice, op string, payload json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validID(sourceDevice, 128) {
		return nil, badRequest("missing or invalid source device")
	}
	switch op {
	case "task_context":
		var req taskContextRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.taskContext(ctx, req)
	case "projects":
		var req pageRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.projects(ctx, req)
	case "tasks":
		var req tasksRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.tasks(ctx, sourceDevice, req)
	case "history":
		var req historyRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.history(ctx, req)
	case "message":
		var req messageRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.message(ctx, sourceDevice, req)
	case "delegate":
		var req delegateRequest
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		return s.delegate(ctx, sourceDevice, req)
	case "delegation":
		var req struct {
			ID string `json:"id"`
		}
		if err := read(payload, &req); err != nil {
			return nil, err
		}
		if !validID(req.ID, 128) {
			return nil, badRequest("invalid delegation ID")
		}
		return s.delegation(ctx, sourceDevice, req.ID)
	default:
		return nil, badRequest("unknown peer resource operation")
	}
}

// Inbox lists the latest locally received messages and delegated tasks.
func (s *Service) Inbox(ctx context.Context) ([]store.PeerRecord, error) {
	rows, err := s.store.ListPeerRecords(ctx, maxInboxPage)
	for i := range rows {
		if rows[i].Op == store.PeerMessage {
			rows[i].ThreadID = rows[i].TargetThreadID
			rows[i].TargetThreadID = ""
		}
	}
	return rows, err
}

func read(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return badRequest("expected a JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return badRequest("invalid request fields")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return badRequest("trailing data")
	}
	return nil
}

func validID(value string, max int) bool {
	return value != "" && len(value) <= max && !strings.ContainsAny(value, " \t\r\n\x00")
}

func optionalID(value string, max int) bool {
	return value == "" || validID(value, max)
}

func badRequest(detail string) error {
	return fmt.Errorf("%w: %s", ErrBadRequest, detail)
}
