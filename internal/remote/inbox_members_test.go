package remote

import (
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestInboxMembershipRepairsDeletedCursorAndMovedRows(t *testing.T) {
	e := testEngine(t)
	project, err := e.CreateProject("destination", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC()
	seed := func(title, owner string, second int) string {
		t.Helper()
		th, err := e.CreateThread(title, "", owner)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.Store().UpdateThread(th.ID, map[string]any{"last_active_at": start.Add(time.Duration(second) * time.Second)}); err != nil {
			t.Fatal(err)
		}
		return th.ID
	}
	newest := seed("Newest", "", 6)
	neighbor := seed("Keep this expanded", "", 5)
	deleted := seed("Remove this cursor owner", "", 4)
	moved := seed("Move this expanded result", "", 3)
	archived := seed("Hide this archived result", "", 2)
	older := seed("Load this next", "", 1)

	cfg := config.RemoteConfig{ThreadLimit: 1}
	rpc := func(req Request) Response { return Handle(e, cfg, req, "direct", "session") }
	first := rpc(Request{Op: OpList})
	if !first.OK || first.InboxRevision == "" {
		t.Fatalf("first page: %+v", first)
	}
	oldPage := rpc(Request{Op: OpMore, Group: GroupRecent, Cursor: encodeCursor(neighbor)})
	if !oldPage.OK || oldPage.InboxRevision != first.InboxRevision || len(oldPage.Threads) != 1 || oldPage.Threads[0].ID != deleted {
		t.Fatalf("old cursor did not lead to deleted row: %+v", oldPage)
	}
	if err := e.Store().UpdateThread(newest, map[string]any{"title": "Renamed"}); err != nil {
		t.Fatal(err)
	}
	if benign := rpc(Request{Op: OpList}); benign.InboxRevision != first.InboxRevision {
		t.Fatalf("title change invalidated membership: %+v", benign)
	}
	if err := e.DeleteThread(deleted); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveThread(moved, project.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(archived, map[string]any{"archived": true}); err != nil {
		t.Fatal(err)
	}
	second := rpc(Request{Op: OpList})
	if !second.OK || second.InboxRevision == first.InboxRevision {
		t.Fatalf("membership change was missed: %+v", second)
	}
	checked := rpc(Request{Op: OpInboxCheck, InboxTailIDs: []string{neighbor, deleted, moved, archived}})
	if !checked.OK || checked.InboxRevision != second.InboxRevision || checked.InboxMembers == nil || len(*checked.InboxMembers) != 2 {
		t.Fatalf("check: %+v", checked)
	}
	byID := make(map[string]InboxMember)
	for _, member := range *checked.InboxMembers {
		byID[member.ID] = member
	}
	live := byID[neighbor]
	if live.ProjectID != "" || live.Cursor != encodeCursor(neighbor) || !live.GroupMore || !live.GlobalMore {
		t.Fatalf("retained Recents row %+v", live)
	}
	if projectMember := byID[moved]; projectMember.ProjectID != project.ID || projectMember.GroupMore || projectMember.Position <= live.Position {
		t.Fatalf("moved row %+v", projectMember)
	}
	next := rpc(Request{Op: OpMore, Group: GroupRecent, Cursor: live.Cursor})
	if !next.OK || len(next.Threads) != 1 || next.Threads[0].ID != older || next.More {
		t.Fatalf("repaired cursor skipped an unseen conversation or restarted: %+v", next)
	}
	onlyGone := rpc(Request{Op: OpInboxCheck, InboxTailIDs: []string{deleted, archived}})
	if !onlyGone.OK || onlyGone.InboxMembers == nil || len(*onlyGone.InboxMembers) != 0 {
		t.Fatalf("missing rows must produce explicit empty membership: %+v", onlyGone)
	}
}

func TestInboxMembershipBoundsAndReadFailure(t *testing.T) {
	e := testEngine(t)
	rpc := func(ids []string) Response {
		return Handle(e, config.RemoteConfig{}, Request{ID: "inbox", Op: OpInboxCheck, InboxTailIDs: ids}, "relay", "session")
	}
	for _, ids := range [][]string{nil, make([]string, maxInboxTailIDs+1), {""}, {"same", "same"}, {strings.Repeat("i", 129)}} {
		if response := rpc(ids); response.OK || response.Code != "bad_request" || response.InboxMembers != nil {
			t.Fatalf("invalid request with %d IDs: %+v", len(ids), response)
		}
	}
	if err := e.Store().Close(); err != nil {
		t.Fatal(err)
	}
	if response := rpc([]string{"available"}); response.OK || response.InboxMembers != nil || response.InboxRevision != "" {
		t.Fatalf("a failed read is not authoritative absence: %+v", response)
	}
}

func TestInboxMembershipAndMoreAgreeWhenActivitiesTie(t *testing.T) {
	e := testEngine(t)
	at := time.Now().UTC().Truncate(time.Second)
	seed := func(title string, rank int) string {
		t.Helper()
		th, err := e.CreateThread(title, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := e.Store().UpdateThread(th.ID, map[string]any{"last_active_at": at, "sort_rank": rank}); err != nil {
			t.Fatal(err)
		}
		return th.ID
	}
	first, second, third := seed("rank 1a", 1), seed("rank 1b", 1), seed("rank 2", 2)
	if first > second {
		first, second = second, first
	}
	rpc := func(req Request) Response {
		return Handle(e, config.RemoteConfig{ThreadLimit: 1}, req, "direct", "session")
	}
	check := rpc(Request{Op: OpInboxCheck, InboxTailIDs: []string{first, second, third}})
	if !check.OK || check.InboxMembers == nil || len(*check.InboxMembers) != 3 {
		t.Fatalf("check: %+v", check)
	}
	members := *check.InboxMembers
	if members[0].ID != third || members[1].ID != second || members[2].ID != first {
		t.Fatalf("member positions: %+v", members)
	}
	next := rpc(Request{Op: OpMore, Group: GroupRecent, Cursor: members[2].Cursor})
	if !next.OK || len(next.Threads) != 1 || next.Threads[0].ID != second {
		t.Fatalf("tie changed between read surfaces: %+v", next)
	}
}
