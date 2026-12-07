package store

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestNewGitHubRepositoryWritesConvergeAcrossAddressesAndKeepReferences(t *testing.T) {
	f := newGraphFixture(t, false)
	const remote = "https://github.com/Example-Org/Code_One"
	evidence := f.event(f.thread, f.turn, "The reviewed repository and issue were verified.")
	first := f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{
			{Kind: "url", Ref: "root", Attrs: map[string]any{"url": remote, "title": "Observed title"}},
			{Kind: "repo", Ref: "issue", Attrs: map[string]any{"url": remote + "/issues/3"}},
		},
		Links:    []graph.LinkInput{{From: "root", To: "issue", Rel: "tracks"}},
		Todos:    []graph.TodoInput{{Title: "Check linked issue", About: "root"}},
		Evidence: []graph.Evidence{evidence},
	})
	root, issue := first.Subjects[0], first.Subjects[1]
	if root.Kind != "repo" || root.Name != "Example-Org/Code_One" || issue.Kind != "url" || issue.Name != remote+"/issues/3" {
		t.Fatalf("wrong classifications: %+v", first.Subjects)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Links) != 1 || view.Links[0].FromID != root.ID || view.Links[0].ToID != issue.ID || len(view.Links[0].Evidence) != 1 ||
		len(view.Todos) != 1 || view.Todos[0].About != root.ID {
		t.Fatalf("classification lost references: %+v", view)
	}
	for _, address := range []string{"https://github.com/example-org/code_one.git", "git@github.com:EXAMPLE-ORG/CODE_ONE.git"} {
		got := f.apply(graph.Batch{Subjects: []graph.SubjectInput{{Kind: "url", Attrs: map[string]any{"url": address}}}})
		if got.Subjects[0].ID != root.ID || got.Subjects[0].Created || got.Subjects[0].Name != root.Name {
			t.Fatalf("clone address diverged: %+v", got.Subjects[0])
		}
	}
	view = f.read(GraphQuery{ID: root.ID})
	stored := slices.IndexFunc(view.Subjects, func(subject GraphSubject) bool { return subject.ID == root.ID })
	if stored < 0 || view.Subjects[stored].Attrs["title"] != "Observed title" || len(view.Subjects[stored].Evidence) != 1 {
		t.Fatalf("classification lost repository observations: %+v", view)
	}
	page := f.apply(graph.Batch{Subjects: []graph.SubjectInput{{Kind: "url", Attrs: map[string]any{"url": remote + "/issues/3"}}}})
	if page.Subjects[0].ID != issue.ID || page.Subjects[0].Created {
		t.Fatalf("issue page diverged: %+v", page.Subjects[0])
	}
}

func TestGitHubClassificationPreservesExistingURLAndItsFrozenReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	const address = "https://github.com/Example-Org/Code_One"
	in := graph.SubjectInput{Kind: "url", Attrs: map[string]any{"url": address}}
	batch := graph.Batch{Subjects: []graph.SubjectInput{in}}
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ReceiptKey = "legacy-github-url"
	var err error
	caller.ReceiptHash, err = HashGraphBatch(batch)
	if err != nil {
		t.Fatal(err)
	}
	var legacy graph.Result
	// Seed an already committed receipt using the old, directly typed row.
	if err := f.s.db.Transaction(func(tx *gorm.DB) error {
		w := graphWriter{tx: tx, cat: graph.MustDefault(), ownerID: f.owner, caller: caller, now: time.Now().UTC()}
		item, err := w.subject(in)
		if err != nil {
			return err
		}
		legacy.Subjects = []graph.SubjectResult{item}
		return w.commit(&legacy)
	}); err != nil {
		t.Fatal(err)
	}
	got, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || !replayed || !reflect.DeepEqual(got, legacy) {
		t.Fatalf("legacy receipt changed: got %+v replayed=%t err=%v want %+v", got, replayed, err, legacy)
	}
	// Use the existing URL as an explicit link endpoint in the new batch so
	// the legacy writer's connected-node rule does not mask classification.
	in.Ref = "repository"
	linked := graph.Batch{Subjects: []graph.SubjectInput{in}, Links: []graph.LinkInput{{From: "repository", To: legacy.Subjects[0].ID, Rel: "has_address"}}}
	newer := f.apply(linked).Subjects[0]
	if newer.Kind != "repo" || newer.ID == legacy.Subjects[0].ID || !newer.Created {
		t.Fatalf("new write rewrote a legacy URL: %+v", newer)
	}
	view := f.read(GraphQuery{ID: legacy.Subjects[0].ID})
	stored := slices.IndexFunc(view.Subjects, func(subject GraphSubject) bool { return subject.ID == legacy.Subjects[0].ID })
	if stored < 0 || view.Subjects[stored].Kind != "url" || view.Subjects[stored].Version != 1 {
		t.Fatalf("existing URL changed: %+v", view.Subjects)
	}
}

func TestGitHubCanonicalWritesReuseMixedCaseLegacyRepositoryKeys(t *testing.T) {
	f := newGraphFixture(t, false)
	subject := graph.SubjectInput{Kind: "repo", Attrs: map[string]any{"url": "https://github.com/Example-Org/Code_One"}}
	root := f.apply(graph.Batch{Subjects: []graph.SubjectInput{subject}}).Subjects[0]
	const oldKey = "github.com/Example-Org/Code_One"
	if err := f.s.db.Model(&GraphSubjectKey{}).Where("subject_id = ?", root.ID).UpdateColumn("value", oldKey).Error; err != nil {
		t.Fatal(err)
	}
	const newKey = "github.com/example-org/code_one"
	id, err := f.s.GraphSubjectID(t.Context(), f.owner, "repo", "url", newKey)
	if err != nil || id != root.ID {
		t.Fatalf("legacy repository lookup: %q %v", id, err)
	}
	// Two case-variant rows from older builds still need a conscious choice.
	duplicate := GraphSubjectKey{OwnerID: f.owner, Kind: "repo", KeyName: "url", Value: newKey, SubjectID: "sj_other"}
	if err := f.s.db.Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	var ambiguity *graph.AmbiguousError
	if _, err := f.s.GraphSubjectID(t.Context(), f.owner, "repo", "url", newKey); !errors.As(err, &ambiguity) {
		t.Fatalf("ambiguous lookup returned %v", err)
	}
	if err := f.applyErr(graph.Batch{Subjects: []graph.SubjectInput{subject}}); !errors.As(err, &ambiguity) {
		t.Fatalf("ambiguous write returned %v", err)
	}
	if err := f.s.db.Delete(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	subject.Attrs["note"] = "Verified ownership"
	added := f.apply(graph.Batch{Subjects: []graph.SubjectInput{subject}}).Subjects[0]
	if added.ID != root.ID || added.Version != root.Version+1 || added.Created {
		t.Fatalf("update did not retain the repository identity: %+v", added)
	}
}

func TestHumanGraphCorrectionClassifiesNewGitHubEndpoints(t *testing.T) {
	f := newGraphFixture(t, false)
	in := correctionAdd("repo-link")
	in.From = &graph.CorrectionEndpoint{Kind: "url", Attrs: map[string]any{"url": "https://github.com/Example-Org/Code_One"}}
	in.To = &graph.CorrectionEndpoint{Kind: "repo", Attrs: map[string]any{"url": "https://github.com/Example-Org/Code_One/pull/3"}}
	added := f.correct(in, nil)
	if replayed := f.correct(in, nil); !replayed.Replayed || replayed.LinkID != added.LinkID || replayed.Revision != added.Revision {
		t.Fatalf("manual retry changed the revision: %+v", replayed)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].ID != added.LinkID {
		t.Fatalf("manual correction graph: %+v", view)
	}
	for _, item := range view.Subjects {
		if (item.ID == view.Links[0].FromID && item.Kind != "repo") || (item.ID == view.Links[0].ToID && item.Kind != "url") {
			t.Fatalf("manual correction linked a misclassified endpoint: %+v", item)
		}
	}
}
