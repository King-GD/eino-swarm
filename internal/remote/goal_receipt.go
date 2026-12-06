package remote

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func handleGoalVerificationReceipt(st *store.Store, req Request, path, sessionID string) Response {
	threadID, turnID := strings.TrimSpace(req.ThreadID), strings.TrimSpace(req.ExpectedTurn)
	if threadID == "" || turnID == "" || req.FromEventSeq <= 0 || req.Before < 0 {
		return fail(req.ID, path, sessionID, "bad_request", "thread_id, expected_turn_id and completion sequence are required with a non-negative offset")
	}
	receipt, err := st.ReadGoalVerificationReceipt(threadID, turnID, req.FromEventSeq)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	// A verification result can be longer than one sealed frame, especially
	// when its output uses multibyte text. Preserve the stored bytes in chunks.
	data, _ := json.Marshal(receipt)
	size := int64(len(data))
	if req.Before > size {
		return fail(req.ID, path, sessionID, "bad_request", "receipt offset is beyond its end")
	}
	next := req.Before + min(int64(FileChunkRaw), size-req.Before)
	resp := okBase(req.ID, path, sessionID)
	resp.FileChunk = &FileChunkView{
		Path: turnID + ":" + strconv.FormatInt(req.FromEventSeq, 10),
		Size: size, MIME: "application/json", Offset: req.Before, NextOffset: next,
		Data: base64.StdEncoding.EncodeToString(data[req.Before:next]), More: next < size,
	}
	return resp
}
