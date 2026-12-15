package server_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestDraftAndRemovalCheckTheSameWaitingRevision(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	row, err := h.app.Store.EnqueueFollowupInput(id, "first", nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	key := "thread:" + id
	draft := map[string]any{"from_followup": map[string]any{"id": row.ID, "seq": row.Seq}, "text": row.Text}
	copy := draftPut(t, h, key, draft, nil, http.StatusOK)
	if !copy.PlanningOnly || copy.FromFollowup != nil {
		t.Fatalf("copy = %+v", copy)
	}
	path := "/api/threads/" + url.PathEscape(id) + "/followups/" + url.PathEscape(row.ID)
	drop := func(query string, expected int) {
		t.Helper()
		res := h.do(http.MethodDelete, path+"?"+query, nil)
		defer res.Body.Close()
		if res.StatusCode != expected {
			t.Fatalf("delete %q = %d, want %d", query, res.StatusCode, expected)
		}
	}
	original := "expected_seq=" + strconv.FormatInt(row.Seq, 10)
	for _, query := range []string{"expected_seq=", "expected_seq=bad", "expected_seq=%zz", original + "&" + original} {
		drop(query, http.StatusBadRequest)
	}
	current, err := h.app.Store.RequeueFollowup(id, row.ID, "newer text")
	if err != nil {
		t.Fatal(err)
	}
	drop(original, http.StatusConflict)
	retained, err := h.app.Store.GetFollowup(id, row.ID)
	if err != nil || retained.Text != current.Text {
		t.Fatalf("newer row = %+v, %v", retained, err)
	}
	cleared, err := h.app.Store.ClearComposerDraft(t.Context(), key, copy.Revision)
	if err != nil {
		t.Fatal(err)
	}
	draft["revision"] = cleared.Revision
	draftPut(t, h, key, draft, nil, http.StatusConflict)
	drop("expected_seq="+strconv.FormatInt(current.Seq, 10), http.StatusNoContent)
	drop(original, http.StatusConflict)
	if _, err := h.app.Store.GetFollowup(id, row.ID); err != store.ErrNotFound {
		t.Fatalf("row after matching delete = %v", err)
	}
}
