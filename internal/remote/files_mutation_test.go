package remote

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilePagesRefuseMembershipChangesAndReloadTheWholeInventory(t *testing.T) {
	for _, listing := range []struct {
		name, directory, query string
	}{
		{name: "directory", directory: "work"},
		{name: "search", query: "artifact"},
	} {
		t.Run(listing.name, func(t *testing.T) {
			e := testEngine(t)
			thread, err := e.CreateThread("Workspace output paths", "", "")
			if err != nil {
				t.Fatal(err)
			}
			root := e.WorkspaceDir(thread.ID)
			const total = 750
			for i := range total {
				name := fmt.Sprintf("artifact-%04d-long-result-name-for-file-pagination.txt", i)
				if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			relay := newFollowupRelay(t, e)
			req := Request{ID: "page", Op: OpFiles, ThreadID: thread.ID, Directory: listing.directory, Text: listing.query}
			first := relay.rpc(t, req)
			if !first.OK || !first.More || len(first.Files) < 2 || first.Next == "" || first.FileView == nil {
				t.Fatalf("first page did not establish a continuation: ok=%t code=%s count=%d", first.OK, first.Code, len(first.Files))
			}
			req.FileRoot = first.FileView.Root
			req.Cursor = first.Next
			foreign := req
			foreign.Text = "long-result-name"
			if got := relay.rpc(t, foreign); got.OK || got.Code != "bad_request" {
				t.Fatalf("another query used the previous cursor: ok=%t code=%s", got.OK, got.Code)
			}
			cursorBody := first.Next[:strings.LastIndex(first.Next, ".")+1]
			outOfBounds := req
			outOfBounds.Cursor = cursorBody + "999999"
			if got := relay.rpc(t, outOfBounds); got.OK || got.Code != "bad_request" {
				t.Fatalf("a cursor past the inventory was accepted: ok=%t code=%s", got.OK, got.Code)
			}
			removed := []FileView{first.Files[0], first.Files[len(first.Files)-1]}
			for _, row := range removed {
				if err := os.Remove(filepath.Join(root, row.Name)); err != nil {
					t.Fatal(err)
				}
			}
			const earlier = "artifact-0000-added-behind-the-cursor.txt"
			const later = "artifact-zeta-added-in-front-of-the-cursor.txt"
			for _, filename := range []string{earlier, later} {
				if err := os.WriteFile(filepath.Join(root, filename), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			stale := relay.rpc(t, req)
			if stale.OK || stale.Code != "file_listing_changed" || len(stale.Files) > 0 || stale.More || stale.Next != "" {
				t.Fatalf("same-size membership change did not refuse old continuation: ok=%t code=%s count=%d", stale.OK, stale.Code, len(stale.Files))
			}
			req.Cursor = ""
			seen := make(map[string]bool, total)
			for count := 0; ; count++ {
				if count >= total {
					t.Fatal("file cursor did not reach the end")
				}
				page := relay.rpc(t, req)
				if !page.OK || (page.More && (page.Next == "" || page.Next == req.Cursor)) {
					t.Fatalf("continuation did not advance: ok=%t code=%s", page.OK, page.Code)
				}
				for _, row := range page.Files {
					if seen[row.Path] {
						t.Fatalf("fresh listing returned a duplicate result: %s", row.Path)
					}
					seen[row.Path] = true
				}
				if !page.More {
					break
				}
				req.Cursor = page.Next
			}
			if len(seen) != total || !seen["work/"+later] || !seen["work/"+earlier] {
				t.Fatalf("reloaded listing returned %d paths, with earlier=%t, later=%t", len(seen), seen["work/"+earlier], seen["work/"+later])
			}
			for _, row := range removed {
				if seen[row.Path] {
					t.Fatalf("reloaded listing kept a removed path: %s", row.Path)
				}
			}
		})
	}
}

func TestPhoneWorkspaceSearchSeesExternalNestedFileChanges(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("Changed workspace", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.WorkspaceDir(thread.ID), "generated")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	relay := newFollowupRelay(t, e)
	lookup := func(want int) {
		t.Helper()
		result := relay.rpc(t, Request{Op: OpFiles, ThreadID: thread.ID, Text: "report"})
		if !result.OK || result.More || len(result.Files) != want || (want == 1 && result.Files[0].Path != "work/generated/report.md") {
			t.Fatalf("current search: ok=%t code=%s files=%+v, want %d hit(s)", result.OK, result.Code, result.Files, want)
		}
	}
	lookup(0)
	file := filepath.Join(dir, "report.md")
	if err := os.WriteFile(file, []byte("result"), 0o600); err != nil {
		t.Fatal(err)
	}
	lookup(1)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	lookup(0)
}
