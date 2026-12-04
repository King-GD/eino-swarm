package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestBasicGraphOffersTheCommittedGitHubRepositoryAndIssueIdentities(t *testing.T) {
	const repository = "https://github.com/Example-Org/Code_One"
	const issue = repository + "/issues/3"
	const original = "The repository " + repository + " tracks issue " + issue + "."
	var calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if !decodeBasicGraphRequest(t, w, r, &req) {
			return
		}
		calls.Add(1)
		switch prompt := req.Messages[0].Content; {
		case strings.HasPrefix(prompt, graphStageSubjectPrompt):
			writeContextFlowReply(w, req.Stream, map[string]any{"content": fmt.Sprintf(
				`{"subjects":[{"kind":"url","attrs":{"url":%q},"quote":%q},{"kind":"repo","attrs":{"url":%q},"quote":%q}]}`,
				repository, "repository "+repository, issue, issue)}, "stop")
		case strings.HasPrefix(prompt, graphStageLinkPrompt):
			var offered graphStageLinkInput
			if err := json.Unmarshal([]byte(req.Messages[1].Content), &offered); err != nil || len(offered.Subjects) != 2 ||
				offered.Subjects[0].Kind != "repo" || offered.Subjects[0].Name != "Example-Org/Code_One" ||
				offered.Subjects[1].Kind != "url" || offered.Subjects[1].Name != issue {
				t.Errorf("semantic stage did not use canonical committed subjects: %+v, %v", offered, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": fmt.Sprintf(`{"links":[{"from":%q,"to":%q,"rel":"tracks","quote":%q}]}`,
				offered.Subjects[0].Handle, offered.Subjects[1].Handle, original)}, "stop")
		default:
			t.Error("unexpected model request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	thread, err := e.CreateThread("Repository observation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Read the record", store.TurnDone)
	event := replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: original})
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone {
		t.Fatalf("basic extraction failed: %+v", done)
	}
	view := readBasicGraph(t, e, thread.ID)
	if len(view.Links) != 1 || view.Links[0].Rel != "tracks" || len(view.Links[0].Evidence) != 1 ||
		view.Links[0].Evidence[0].Seq != event.Seq || view.Links[0].Evidence[0].Span == nil {
		t.Fatalf("relationship lost original evidence: %+v", view)
	}
	if done := runBasicGraph(t, e, thread.ID); done.Status != store.TurnDone || calls.Load() != 2 || readBasicGraph(t, e, thread.ID).Revision != view.Revision {
		t.Fatalf("staged repository receipt did not replay: %+v, model calls=%d", done, calls.Load())
	}
}

func TestDetailedSemanticReviewUsesRepositoryClassificationBeforeCheckingEndpoints(t *testing.T) {
	const repository = "https://github.com/Example-Org/Code_One"
	const issue = repository + "/pull/3"
	const observed = "Repository " + repository + " opened review " + issue
	source := graphSemanticSource{Text: observed, Seq: 8}
	claim := graphSemanticFact{
		From:      graphSemanticEntity{Kind: "url", Attrs: map[string]any{"url": repository}},
		To:        graphSemanticEntity{Kind: "repo", Attrs: map[string]any{"url": issue}},
		Rel:       "opened",
		Citations: []graph.Citation{{SourceRef: 8, Quote: observed}},
	}
	review, err := source.reviewNewFact("conversation", claim)
	if err != nil {
		t.Fatal(err)
	}
	from, fromOK := review.From.(graphSemanticEntity)
	to, toOK := review.To.(graphSemanticEntity)
	if !fromOK || !toOK || from.Kind != "repo" || to.Kind != "url" || !source.reviewEndpointsMatch(claim, review) {
		t.Fatalf("review did not see canonical endpoints: %+v %v", review, err)
	}
	batch, err := graphBatchFromProposal(source, graphSemanticProposal{Facts: []graphSemanticFact{claim}}, &graphSemanticState{}, nil)
	if err != nil || len(batch.Subjects) != 2 || batch.Subjects[0].Kind != "url" || batch.Subjects[1].Kind != "repo" {
		t.Fatalf("review changed the original write receipt input: %+v %v", batch, err)
	}
	claim.To.Attrs["url"] = "git@github.com:example-org/code_one.git"
	if _, err := source.reviewNewFact("conversation", claim); err == nil || !strings.Contains(err.Error(), "different subjects") {
		t.Fatalf("two locators of one repository were treated as separate subjects: %v", err)
	}
	standalone := graph.SubjectInput{Kind: "url", Attrs: map[string]any{"url": "git@github.com:example-org/code_one.git"},
		Citations: []graph.Citation{{SourceRef: 8, Quote: observed}}}
	if err := source.reviewNewStandaloneSubject("conversation", standalone); err != nil {
		t.Fatalf("standalone preflight still required a generic URL: %v", err)
	}
}

func TestLegacyGraphPreviewUsesTheSameRepositoryKindAndPublicAddress(t *testing.T) {
	view := previewGraph(store.GraphView{}, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "url", Attrs: map[string]any{
		"url": "https://name:fake-secret@github.com/Example-Org/Code_One",
	}}}})
	if len(view.Subjects) != 1 || view.Subjects[0].Kind != "repo" || view.Subjects[0].Name != "Example-Org/Code_One" ||
		view.Subjects[0].Attrs["url"] != "https://github.com/Example-Org/Code_One" || view.Subjects[0].Attrs["credential"] != nil {
		t.Fatalf("preview exposed unsafe or differently typed data: %+v", view.Subjects)
	}
}
