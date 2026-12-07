package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// One bounded immutable snapshot per link. Keep the pairlink frame cap even
// when graph attributes or to-do results are individually larger than a frame.
const maxGraphTransferBytes = 64 << 20

type graphTransfer struct {
	id, threadID, projectID string
	generation, revision    int64
	body                    []byte
}

func (p *LinkPump) graphTransferReply(req Request) Response {
	refuse := func(code, message string) Response {
		return fail(truncate(req.ID, 128), p.currentPath(), p.sessionID, code, message)
	}
	if req.V != 0 && req.V != ProtocolV {
		return refuse("bad_version", "unsupported protocol version")
	}
	if p.eng == nil || len(req.ID) > 128 || len(req.GraphTransferID) > 128 ||
		(req.ThreadID == "") == (req.ProjectID == "") || req.Offset < 0 {
		return refuse("bad_request", "invalid graph transfer request")
	}

	p.graphMu.Lock()
	defer p.graphMu.Unlock()
	if p.graphClosed {
		return refuse("transfer_expired", "graph link is closed")
	}
	if req.GraphTransferID == "" {
		if req.Op != OpGraph || !req.GraphChunks || req.Offset != 0 {
			return refuse("bad_request", "first graph chunk must start at zero")
		}
		p.graphTransfer = nil
		reply := readPhoneGraph(p.eng, req, p.currentPath(), p.sessionID)
		if !reply.OK {
			return reply
		}
		graph := reply.Graph
		body, err := json.Marshal(graph)
		if err != nil {
			return refuse("read_failed", "graph cannot be encoded")
		}
		reply.Graph = nil
		envelope, err := json.Marshal(reply)
		if err != nil {
			return refuse("read_failed", "graph reply cannot be encoded")
		}
		if len(envelope)+len(`,"graph":`)+len(body) <= plaintextBudget() {
			reply.Graph = graph
			return reply
		}
		if len(body) > maxGraphTransferBytes {
			return refuse("graph_transfer_too_large", "graph details exceed the phone transfer limit")
		}
		p.graphTransfer = &graphTransfer{
			id: store.NewID("gt_"), threadID: req.ThreadID, projectID: req.ProjectID,
			generation: *reply.DataGeneration, revision: graph.Revision, body: body,
		}
	} else {
		transfer := p.graphTransfer
		if transfer == nil || transfer.id != req.GraphTransferID ||
			transfer.threadID != req.ThreadID || transfer.projectID != req.ProjectID {
			return refuse("transfer_expired", "graph transfer is unavailable for this scope")
		}
		if req.Op == OpGraphCancel {
			p.graphTransfer = nil
			return okBase(req.ID, p.currentPath(), p.sessionID)
		}
		if req.Offset >= int64(len(transfer.body)) || req.Offset%FileChunkRaw != 0 {
			return refuse("bad_request", "invalid graph chunk offset")
		}
		if err := requireGraphScope(context.Background(), p.eng, req); err != nil {
			p.graphTransfer = nil
			return mapErr(req.ID, p.currentPath(), p.sessionID, err)
		}
		if err := checkGraphGeneration(p.eng, transfer.generation); err != nil {
			p.graphTransfer = nil
			return mapErr(req.ID, p.currentPath(), p.sessionID, err)
		}
	}

	transfer := p.graphTransfer
	start := int(req.Offset)
	end := min(start+FileChunkRaw, len(transfer.body))
	reply := okBase(req.ID, p.currentPath(), p.sessionID)
	reply.DataGeneration = &transfer.generation
	reply.Graph = &GraphReply{Owner: transfer.threadID + transfer.projectID, Revision: transfer.revision, Chunk: &GraphChunk{
		ID: transfer.id, Size: len(transfer.body), Offset: start, NextOffset: end,
		Data: base64.StdEncoding.EncodeToString(transfer.body[start:end]),
	}}
	if end == len(transfer.body) {
		p.graphTransfer = nil
	}
	return reply
}

func (p *LinkPump) stopGraphTransfer() {
	p.graphMu.Lock()
	defer p.graphMu.Unlock()
	p.graphClosed = true
	p.graphTransfer = nil
}
