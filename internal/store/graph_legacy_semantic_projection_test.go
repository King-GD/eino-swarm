package store

import (
	"fmt"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func legacySemanticTurn(f *graphFixture, mode string) *Turn {
	f.t.Helper()
	turn := &Turn{ThreadID: f.owner, ProjectID: f.project, Status: TurnDone,
		GraphTools: true, GraphReplay: mode != "", GraphReplayMode: mode}
	if err := f.s.CreateTurn(turn); err != nil {
		f.t.Fatal(err)
	}
	return turn
}

func eventEvidence(event Event) graph.Evidence {
	return graph.Evidence{ThreadID: event.ThreadID, TurnID: event.TurnID, Seq: event.Seq}
}

const oldRecap = "The report was derived from the review."

func writeLegacySemanticRecap(f *graphFixture, anchor Event, refs ...graph.Evidence) graph.Result {
	f.t.Helper()
	job := legacySemanticTurn(f, "semantic")
	batch := graph.Batch{Evidence: append([]graph.Evidence{eventEvidence(anchor)}, refs...),
		Subjects: []graph.SubjectInput{
			{Ref: "report", Kind: "repo", Attrs: map[string]any{"path": "fixture/projection-report"}},
			{Ref: "review", Kind: "repo", Attrs: map[string]any{"path": "fixture/projection-review"}},
		},
		Links: []graph.LinkInput{{From: "report", To: "review", Rel: "derived_from",
			Attrs: map[string]any{"edition": "previous"}}},
	}
	caller := f.caller(f.thread, job, "")
	caller.ReceiptKey = fmt.Sprintf("%s%s:%d", GraphSemanticReceiptPrefix, f.owner, anchor.ID)
	hash, err := HashGraphBatch(batch)
	if err != nil {
		f.t.Fatal(err)
	}
	caller.ReceiptHash = hash
	return f.citedApply(caller, batch, nil)
}

func TestLegacySemanticRecapProjectionRequiresTheExactDoneAnchorAndNoOtherEvidenceKind(t *testing.T) {
	for _, name := range []string{"anchor", "additional done", "missing writer", "contradictory writer", "later source",
		"wrong anchor", "modern receipt", "external URL", "verified span", "nonterminal result",
		"wrong physical thread", "work record recap", "malformed receipt hash"} {
		t.Run(name, func(t *testing.T) {
			f := newGraphFixture(t, true)
			source := legacySemanticTurn(f, "")
			anchor := f.citationEvent(source, "done", "", oldRecap)
			otherDone := f.citationEvent(legacySemanticTurn(f, ""), "done", "", "The findings were discussed.")
			tool := f.citationEvent(source, "tool_result", "inspect", "Original inspection.")
			foreignThread, foreignTurn := f.newTurn()
			foreign := f.citationEvent(foreignTurn, "done", "", oldRecap)
			if foreign.ThreadID == f.owner || foreign.ThreadID != foreignThread.ID {
				t.Fatal("fixture did not create another physical thread")
			}
			var extra []graph.Evidence
			if name == "additional done" {
				extra = append(extra, eventEvidence(otherDone))
			}
			legacy := writeLegacySemanticRecap(f, anchor, extra...)
			changeEvidence := func(refs ...graph.Evidence) {
				t.Helper()
				if err := f.s.DB().Model(&GraphLink{}).Where("id = ?", legacy.Links[0].ID).UpdateColumn("evidence", evidenceJSON(refs)).Error; err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "missing writer", "contradictory writer":
				var link GraphLink
				if err := f.s.DB().Take(&link, "id = ?", legacy.Links[0].ID).Error; err != nil {
					t.Fatal(err)
				}
				query := f.s.DB().Where("id = ?", link.TurnID)
				if name == "missing writer" {
					if err := query.Delete(&Turn{}).Error; err != nil {
						t.Fatal(err)
					}
				} else if err := query.Model(&Turn{}).UpdateColumn("graph_replay", false).Error; err != nil {
					t.Fatal(err)
				}
			case "later source":
				late := f.citationEvent(legacySemanticTurn(f, ""), "done", "", oldRecap)
				changeEvidence(eventEvidence(anchor), eventEvidence(late))
			case "wrong anchor":
				changeEvidence(eventEvidence(otherDone))
			case "modern receipt":
				key := fmt.Sprintf("%s%s:%d", GraphSemanticTimelineReceiptPrefix, f.owner, anchor.ID)
				if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, legacy.Revision).UpdateColumn("request_key", key).Error; err != nil {
					t.Fatal(err)
				}
			case "external URL":
				changeEvidence(eventEvidence(anchor), graph.Evidence{URL: "https://archive.example.test/edition"})
			case "verified span":
				cited := eventEvidence(anchor)
				cited.Span = &graph.EvidenceSpan{Start: 0, End: len(oldRecap), SHA256: graphTextSHA(oldRecap), EventSHA256: graphTextSHA(oldRecap)}
				changeEvidence(cited)
			case "nonterminal result":
				changeEvidence(eventEvidence(anchor), eventEvidence(tool))
			case "wrong physical thread":
				changeEvidence(eventEvidence(anchor), eventEvidence(foreign))
			case "work record recap":
				if err := f.s.DB().Model(&Event{}).Where("id = ?", anchor.ID).UpdateColumn("work_record_payload", true).Error; err != nil {
					t.Fatal(err)
				}
			case "malformed receipt hash":
				if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, legacy.Revision).
					UpdateColumn("request_hash", "malformed").Error; err != nil {
					t.Fatal(err)
				}
			}
			wantFlag := name == "anchor" || name == "additional done" || name == "missing writer"
			for _, query := range []GraphQuery{{All: true}, {ID: legacy.Links[0].From}} {
				got := f.read(query)
				if len(got.Links) != 1 || got.Links[0].ID != legacy.Links[0].ID {
					t.Fatalf("projection lost the historical relationship: %d links", len(got.Links))
				}
				if got.Links[0].UnverifiedLegacyReplay != wantFlag {
					t.Errorf("legacy provenance flag = %t, want %t", got.Links[0].UnverifiedLegacyReplay, wantFlag)
				}
			}
			if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil {
				t.Fatal(err)
			}
			project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
			if err != nil || (len(project.Links) == 0) != wantFlag {
				t.Fatalf("merge selected the wrong relationships: %d links, err=%v", len(project.Links), err)
			}
		})
	}
}
