package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const maxInboxTailIDs = 128

// InboxMember describes the current placement of one already-loaded row. A
// live member has no idle cursor. A missing ID is absent from the live catalog.
type InboxMember struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id,omitempty"`
	Position   int    `json:"position"`
	Cursor     string `json:"cursor,omitempty"`
	GroupMore  bool   `json:"group_more,omitempty"`
	GlobalMore bool   `json:"global_more,omitempty"`
}

// Ordinary activity can change list order every poll. Only project membership
// and presence in the unarchived catalog invalidate tail membership.
func inboxRevision(all []store.Thread) string {
	keys := make([]string, 0, len(all))
	for _, th := range all {
		keys = append(keys, strconv.Quote(th.ID)+strconv.Quote(th.ProjectID))
	}
	sort.Strings(keys)
	hash := sha256.New()
	for _, key := range keys {
		_, _ = hash.Write([]byte(key))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func handleInboxCheck(eng *engine.Engine, req Request, path, sessionID string) Response {
	if len(req.InboxTailIDs) == 0 || len(req.InboxTailIDs) > maxInboxTailIDs {
		return fail(req.ID, path, sessionID, "bad_request", "invalid inbox check size")
	}
	wanted := make(map[string]bool, len(req.InboxTailIDs))
	for _, id := range req.InboxTailIDs {
		if id == "" || len(id) > 128 || wanted[id] {
			return fail(req.ID, path, sessionID, "bad_request", "invalid inbox member id")
		}
		wanted[id] = true
	}
	all, err := eng.Store().ListThreadInboxKeys()
	if err != nil {
		return fail(req.ID, path, sessionID, "", fmtErr(err))
	}
	sortInboxByActivity(all)
	active := make(map[string]bool)
	for _, id := range eng.Running() {
		active[id] = true
	}
	for _, id := range eng.Waiting() {
		active[id] = true
	}
	members := make([]InboxMember, 0, len(wanted))
	laterGroup := make(map[string]bool)
	var laterIdle bool
	for i := len(all) - 1; i >= 0; i-- {
		th := all[i]
		isIdle := !active[th.ID]
		if wanted[th.ID] {
			row := InboxMember{ID: th.ID, ProjectID: th.ProjectID, Position: i + 1}
			if isIdle {
				row.Cursor = encodeCursor(th.ID)
				row.GroupMore, row.GlobalMore = laterGroup[th.ProjectID], laterIdle
			}
			members = append(members, row)
		}
		if isIdle {
			laterGroup[th.ProjectID], laterIdle = true, true
		}
	}
	resp := okBase(req.ID, path, sessionID)
	resp.InboxRevision, resp.InboxMembers = inboxRevision(all), &members
	raw, _ := json.Marshal(resp)
	if len(raw) > plaintextBudget() {
		return fail(req.ID, path, sessionID, "too_large", "inbox members do not fit one frame")
	}
	return resp
}
