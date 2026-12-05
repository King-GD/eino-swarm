package remote

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// GraphReply is the phone's read-only graph. Revision is the whole-graph
// change counter; a phone that sends the revision and owner it already holds
// gets Unchanged and no rows, so polling costs one small frame.
type GraphReply struct {
	Owner     string               `json:"owner,omitempty"`
	Revision  int64                `json:"revision"`
	Unchanged bool                 `json:"unchanged,omitempty"`
	Subjects  []store.GraphSubject `json:"subjects,omitempty"`
	Links     []store.GraphLink    `json:"links,omitempty"`
	Todos     []store.GraphTodo    `json:"todos,omitempty"`
	Total     int                  `json:"total,omitempty"`
	More      bool                 `json:"more,omitempty"`
	Chunk     *GraphChunk          `json:"chunk,omitempty"`
}

// GraphChunk carries a contiguous part of one immutable graph reply.
type GraphChunk struct {
	ID         string `json:"id"`
	Size       int    `json:"size"`
	Offset     int    `json:"offset"`
	NextOffset int    `json:"next_offset"`
	Data       string `json:"data"`
}

func handleGraphMerge(eng *engine.Engine, req Request, path, sessionID string) Response {
	if req.ThreadID == "" || req.ProjectID == "" {
		return fail(req.ID, path, sessionID, "bad_request", "graph_merge needs thread_id and project_id")
	}
	if _, err := eng.MergeTaskGraph(context.Background(), req.ThreadID, req.ProjectID); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	return okBase(req.ID, path, sessionID)
}

func handleGraphReplay(eng *engine.Engine, req Request, enrich bool, path, sessionID string) Response {
	if req.ThreadID == "" || req.ProjectID != "" {
		return fail(req.ID, path, sessionID, "bad_request", "graph replay needs a task scope")
	}
	if req.GraphClear && (enrich || req.GraphOwner == "") {
		return fail(req.ID, path, sessionID, "bad_request", "clearing a graph requires a local replay and a confirmed graph owner")
	}
	if req.GraphEnrichmentMode != "" && (!enrich || req.GraphEnrichmentMode != graph.EnrichmentModeSubjectsAndLinks) {
		return fail(req.ID, path, sessionID, "bad_request", "unknown graph enrichment mode")
	}
	var turn *store.Turn
	var err error
	switch {
	case req.GraphEnrichmentMode == graph.EnrichmentModeSubjectsAndLinks:
		turn, err = eng.EnrichGraphBasic(req.ThreadID)
	case enrich:
		turn, err = eng.EnrichGraph(req.ThreadID)
	default:
		turn, err = eng.ExtractGraph(req.ThreadID, req.GraphClear, req.GraphOwner)
	}
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	resp := okBase(req.ID, path, sessionID)
	resp.TurnID = turn.ID
	return resp
}

// handleGraph retains the original one-frame response for older phones.
func handleGraph(eng *engine.Engine, req Request, path, sessionID string) Response {
	resp := readPhoneGraph(eng, req, path, sessionID)
	if !resp.OK {
		return resp
	}
	raw, err := json.Marshal(resp)
	switch {
	case err != nil:
		return fail(req.ID, path, sessionID, "read_failed", "graph cannot be encoded")
	case len(raw) > plaintextBudget():
		return fail(req.ID, path, sessionID, "graph_too_large", "graph details exceed the legacy phone reply size")
	default:
		return resp
	}
}

func readPhoneGraph(eng *engine.Engine, req Request, path, sessionID string) Response {
	owner := req.ThreadID + req.ProjectID
	if (req.ThreadID == "") == (req.ProjectID == "") || req.Since < 0 || req.Offset != 0 {
		return fail(req.ID, path, sessionID, "bad_request", "graph needs exactly one scope and a valid starting revision")
	}
	if err := eng.RejectIfBackup(); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	generation, err := eng.DataGeneration()
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	ctx := context.Background()
	resp := okBase(req.ID, path, sessionID)
	resp.DataGeneration = &generation
	if req.Since > 0 && req.GraphOwner == owner {
		if err := requireGraphScope(ctx, eng, req); err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		revision, err := eng.Store().GraphRevisionOf(ctx, owner)
		if err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		if req.Since == revision {
			resp.Graph = &GraphReply{Owner: owner, Revision: revision, Unchanged: true}
		}
	}
	if resp.Graph == nil {
		query := store.GraphQuery{Limit: -1, All: true}
		var view store.GraphView
		if req.ThreadID != "" {
			view, err = eng.ReadThreadGraph(ctx, req.ThreadID, query)
		} else {
			view, err = eng.ReadProjectGraph(ctx, req.ProjectID, query)
		}
		if err != nil {
			return mapErr(req.ID, path, sessionID, err)
		}
		resp.Graph = &GraphReply{Owner: view.OwnerID, Revision: view.Revision, Subjects: view.Subjects,
			Links: view.Links, Todos: view.Todos, Total: view.Total, More: view.More}
	}
	if err := checkGraphGeneration(eng, generation); err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	return resp
}

func requireGraphScope(ctx context.Context, eng *engine.Engine, req Request) error {
	if req.ThreadID != "" {
		_, err := eng.Store().ThreadGraphOwner(ctx, req.ThreadID)
		return err
	}
	_, err := eng.GetProject(req.ProjectID)
	return err
}

func checkGraphGeneration(eng *engine.Engine, expected int64) error {
	if err := eng.RejectIfBackup(); err != nil {
		return err
	}
	generation, err := eng.DataGeneration()
	if err == nil && generation != expected {
		return engine.ErrBackupBusy
	}
	return err
}

func (p *LinkPump) dispatchGraph(req Request) {
	req.Op = strings.TrimSpace(req.Op)
	if req.Op == OpGraph && !req.GraphChunks && req.GraphTransferID == "" {
		p.reply(HandleWith(p.eng, p.cfg, p.stage, req, p.currentPath(), p.sessionID))
		return
	}
	p.reply(p.graphTransferReply(req))
}
