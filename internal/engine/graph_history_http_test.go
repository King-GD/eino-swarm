package engine

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type graphSourceOffer struct {
	Ref      int64                        `json:"__zwai_graph_source_ref"`
	Passages []store.GraphCitationPassage `json:"__zwai_graph_passages"`
}

func graphFixturePassage(t *testing.T, request scheduleCompletionRequest, callID string) (int64, string) {
	t.Helper()
	var offered graphSourceOffer
	if err := json.Unmarshal([]byte(scriptedToolReceipt(request, callID)), &offered); err != nil {
		t.Errorf("source offer: %v", err)
	}
	for _, p := range offered.Passages {
		if p.Label == "stdout" {
			if !regexp.MustCompile(fmt.Sprintf(`^%d:p_[0-9]{9}$`, offered.Ref)).MatchString(p.ID) {
				t.Errorf("expected a source-bound numeric selector, got %q", p.ID)
			}
			return offered.Ref, p.ID
		}
	}
	t.Error("no verified stdout passage at the model boundary")
	return 0, ""
}

// Reproduce the shape of a write that used exact names in five relationships
// without declaring refs. Exercise both endpoints and a to-do in the first batch.
func TestGraphHistoryCommitsUniqueBatchIdentitiesOnTheFirstWrite(t *testing.T) {
	const proof = "Aster and Birch publish Atlas. Cleo reviewed Atlas for Aster. Delta distributed Atlas. Review Atlas."
	relations := [][3]string{
		{"Aster", "publishes", "Atlas"}, {"Cleo", "reviewed", "Atlas"}, {"Cleo", "reviews-for", "Aster"},
		{"Birch", "publishes", "Atlas"}, {"Delta", "distributed", "Atlas"},
	}
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			panelAdmissionCall(w, request, "source", "exec", fmt.Sprintf(`{"command":"printf '%s'"}`, proof))
		case 2:
			_, handle := graphFixturePassage(t, request, "source")
			cites := []map[string]string{{"passage": handle}}
			var subjects, links []map[string]any
			for _, name := range []string{"Atlas", "Cleo", "Aster", "Birch", "Delta"} {
				kind := "company"
				if name == "Atlas" {
					kind = "other"
				} else if name == "Cleo" {
					kind = "person"
				}
				subjects = append(subjects, map[string]any{"kind": kind, "attrs": map[string]string{"name": name}, "citations": cites})
			}
			for _, edge := range relations {
				links = append(links, map[string]any{"from": edge[0], "rel": edge[1], "to": edge[2], "citations": cites})
			}
			raw, _ := json.Marshal(map[string]any{
				"subjects": subjects, "links": links,
				"todos": []map[string]any{{"title": "Review Atlas", "about": "Atlas", "citations": cites}},
			})
			panelAdmissionCall(w, request, "batch", ToolUpdateGraph, string(raw))
		case 3:
			got := scriptedToolReceipt(request, "batch")
			if !strings.Contains(got, `"revision":1`) || !strings.Contains(got, `"normalized_arguments":true`) {
				t.Errorf("first write failed: %s", got)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Reviewed."}, "stop")
		default:
			t.Errorf("unexpected retry %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Stopped."}, "stop")
		}
	})
	threadID, turnID := runGraphHistoryTurn(t, e, requests, 3)
	view, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 1 || len(view.Subjects) != 5 || len(view.Links) != 5 || len(view.Todos) != 1 {
		t.Fatalf("first batch: %+v, %v", view, err)
	}
	names := map[string]string{}
	for _, s := range view.Subjects {
		names[s.ID] = s.Name
		checkGraphHistoryEvidence(t, e, turnID, s.Evidence, proof)
	}
	edges := map[[3]string]bool{}
	for _, link := range view.Links {
		edges[[3]string{names[link.FromID], link.Rel, names[link.ToID]}] = true
		checkGraphHistoryEvidence(t, e, turnID, link.Evidence, proof)
	}
	for _, edge := range relations {
		if !edges[edge] {
			t.Errorf("missing directed relationship: %v", edge)
		}
	}
	if names[view.Todos[0].About] != "Atlas" {
		t.Errorf("wrong to-do subject: %+v", view.Todos[0])
	}
	checkGraphHistoryEvidence(t, e, turnID, view.Todos[0].OriginEvidence, proof)
}

func runGraphHistoryTurn(t *testing.T, e *Engine, requests *scheduleCompletionHTTP, count int) (string, string) {
	t.Helper()
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Archive observations", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Review the archive.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || len(requests.snapshot()) != count {
		t.Fatalf("status=%s requests=%d err=%s", got.Status, len(requests.snapshot()), got.Error)
	}
	return thread.ID, turn.ID
}

func checkGraphHistoryEvidence(t *testing.T, e *Engine, turnID string, evidence []graph.Evidence, proof string) {
	t.Helper()
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind != "tool_result" || event.ToolCallID != "source" {
			continue
		}
		raw := fmt.Sprintf("%q", proof)
		start := strings.Index(event.Text, raw)
		if len(evidence) != 1 || evidence[0].Seq != event.Seq || evidence[0].TurnID != turnID || evidence[0].ThreadID != event.ThreadID ||
			evidence[0].Span == nil || start < 0 || evidence[0].Span.Start != start || evidence[0].Span.End != start+len(raw) ||
			evidence[0].Span.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) ||
			evidence[0].Span.EventSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(event.Text))) {
			t.Errorf("wrong source or passage bytes: %+v", evidence)
		}
		return
	}
	t.Fatal("missing original tool result")
}

func TestGraphHistoryRefusalOffersOnlyTheVerifiedSourceForOneCorrection(t *testing.T) {
	const proof = "The sealed copy passed verification. Confidential marker 725."
	for _, kind := range []string{"mistyped selector", "ambiguous quote", "missing source"} {
		t.Run(kind, func(t *testing.T) {
			var ref int64
			var handle string
			e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
				switch step {
				case 1:
					panelAdmissionCall(w, req, "source", "exec", fmt.Sprintf(`{"command":"printf '%s'"}`, proof))
				case 2:
					ref, handle = graphFixturePassage(t, req, "source")
					panelAdmissionCall(w, req, "pick", ToolReadGraph, fmt.Sprintf(`{"sources":true,"source_ref":%d}`, ref))
				case 3:
					if !strings.Contains(scriptedToolReceipt(req, "pick"), handle) {
						t.Errorf("explicit source lookup did not offer the same selector %q", handle)
					}
					citation := fmt.Sprintf(`{"passage":"%sX"}`, handle)
					if kind == "ambiguous quote" {
						citation = fmt.Sprintf(`{"source_ref":%d,"quote":"e"}`, ref)
					} else if kind == "missing source" {
						citation = fmt.Sprintf(`{"source_ref":%d,"quote":"copy"}`, ref+100)
					}
					args := fmt.Sprintf(`{"links":[],"todos":[{"title":"Good row","citations":[{"passage":%q}]},{"title":"Verify copy","citations":[{"passage":%q},%s]}]}`, handle, handle, citation)
					panelAdmissionCall(w, req, "rejected", ToolUpdateGraph, args)
				case 4:
					raw := scriptedToolReceipt(req, "rejected")
					var feedback struct {
						OK        bool                         `json:"ok"`
						Error     string                       `json:"error"`
						SourceRef int64                        `json:"source_ref"`
						Passages  []store.GraphCitationPassage `json:"passages"`
					}
					if err := json.Unmarshal([]byte(raw), &feedback); err != nil || feedback.OK ||
						!strings.Contains(feedback.Error, "todos[1]") || !strings.Contains(feedback.Error, "citations[1]") {
						t.Errorf("missing exact failing citation: %s (err=%v)", raw, err)
					}
					if kind == "missing source" {
						if feedback.SourceRef != 0 || len(feedback.Passages) != 0 || strings.Contains(feedback.Error, "source_refs") ||
							!strings.Contains(feedback.Error, "read_graph") {
							t.Errorf("unverified source exposed passages or gave obsolete instructions: %s", raw)
						}
					} else {
						selected := ""
						for _, p := range feedback.Passages {
							if p.Label == "stdout" && p.Text == fmt.Sprintf("%q", proof) {
								selected = p.ID
							}
						}
						if feedback.SourceRef != ref || selected != handle || selected == "" {
							t.Errorf("refusal lacked the selectable original result: %s", raw)
						} else {
							handle = selected
						}
					}
					args := fmt.Sprintf(`{"links":[],"todos":[{"title":"Verify copy","citations":[{"passage":%q}]}]}`, handle)
					panelAdmissionCall(w, req, "corrected", ToolUpdateGraph, args)
				case 5:
					if !strings.Contains(scriptedToolReceipt(req, "corrected"), `"revision":1`) {
						t.Error("the corrected batch did not commit as revision one")
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
				default:
					t.Errorf("unexpected request %d", step)
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Stopped."}, "stop")
				}
			})
			threadID, turnID := runGraphHistoryTurn(t, e, requests, 5)
			view, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true})
			if err != nil || view.Revision != 1 || len(view.Todos) != 1 || view.Todos[0].Title != "Verify copy" {
				t.Fatalf("refused batch left partial state: %+v err=%v", view, err)
			}
			checkGraphHistoryEvidence(t, e, turnID, view.Todos[0].OriginEvidence, proof)
			events, err := e.store.ListTurnEvents(turnID)
			if err != nil {
				t.Fatal(err)
			}
			results := 0
			for _, ev := range events {
				if ev.Kind == "tool_result" && (ev.ToolCallID == "rejected" || ev.ToolCallID == "pick") {
					results++
					if !ev.WorkRecordPayload || ev.GraphWrite || strings.Contains(ev.Text, proof) {
						t.Errorf("graph diagnostics exposed evidence or recorded a false write: %s", ev.Text)
					}
				}
			}
			messages, err := e.store.ListMessages(threadID)
			if err != nil || results != 2 {
				t.Fatalf("missing graph receipts: %d, %v", results, err)
			}
			for _, m := range messages {
				if (m.ToolCallID == "rejected" || m.ToolCallID == "pick") && strings.Contains(m.Content, proof) {
					t.Error("the graph transcript copied private passage text")
				}
			}
		})
	}
}

// Exercise a saved subject and action, then a new independently cited endpoint.
// An incorrect action version must roll back the entire second batch.
func TestGraphHistoryRepairedItemsStillRequireCurrentVersion(t *testing.T) {
	const proof = "Aster published the first Atlas edition."
	var from, todo, handle string
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			panelAdmissionCall(w, request, "seed-source", "exec", `{"command":"printf 'Aster plans to publish Atlas.'"}`)
		case 2:
			_, first := graphFixturePassage(t, request, "seed-source")
			args := fmt.Sprintf(`{"subjects":[{"kind":"company","attrs":{"name":"Aster"},"citations":[{"passage":%[1]q}]}],"links":[],"todos":[{"title":"Publish Atlas","citations":[{"passage":%[1]q}]}]}`, first)
			panelAdmissionCall(w, request, "seed", ToolUpdateGraph, args)
		case 3:
			var receipt struct{ Result graph.Result }
			if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "seed")), &receipt); err != nil || len(receipt.Result.Subjects) != 1 || len(receipt.Result.Todos) != 1 || receipt.Result.Todos[0].Version != 1 {
				t.Error("initial write missing")
			} else {
				from, todo = receipt.Result.Subjects[0].ID, receipt.Result.Todos[0].ID
			}
			panelAdmissionCall(w, request, "source", "exec", fmt.Sprintf(`{"command":"printf '%s'"}`, proof))
		case 4, 5:
			version, call := 2, "stale"
			if step == 4 {
				_, handle = graphFixturePassage(t, request, "source")
			} else {
				if raw := scriptedToolReceipt(request, "stale"); !strings.Contains(raw, `"ok":false`) || !strings.Contains(raw, "version") {
					t.Errorf("version check was bypassed: %s", raw)
				}
				version, call = 1, "fixed"
			}
			args := fmt.Sprintf(`{"subjects":[{"id":%[1]q,"attrs":{},"result":%[2]q,"status":"done","version":%[3]d,"citations":[{"passage":%[4]q}]}],"links":[{"from":%[5]q,"to":{"ref":"edition","kind":"other","attrs":{"name":"Atlas"},"citations":[{"passage":%[4]q}]},"rel":"published","detail":%[2]q,"citations":[{"passage":%[4]q}]}]}`, todo, proof, version, handle, from)
			panelAdmissionCall(w, request, call, ToolUpdateGraph, args)
		case 6:
			receipt := scriptedToolReceipt(request, "fixed")
			if !strings.Contains(receipt, `"revision":2`) || !strings.Contains(receipt, `"normalized_arguments":true`) {
				t.Errorf("wrong corrected receipt: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Published."}, "stop")
		default:
			t.Errorf("unexpected request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Stopped."}, "stop")
		}
	})
	threadID, turnID := runGraphHistoryTurn(t, e, requests, 6)
	view, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 2 || len(view.Subjects) != 2 || len(view.Links) != 1 || len(view.Todos) != 1 {
		t.Fatalf("partial or duplicate writes: %+v err=%v", view, err)
	}
	link, action := view.Links[0], view.Todos[0]
	if link.FromID != from || link.ToID == from || link.Rel != "published" || link.Attrs["detail"] != proof ||
		action.ID != todo || action.Version != 2 || action.Status != graph.TodoDone || action.Result != proof {
		t.Fatalf("unexpected edge or action: %+v, %+v", link, action)
	}
	checkGraphHistoryEvidence(t, e, turnID, link.Evidence, proof)
	checkGraphHistoryEvidence(t, e, turnID, action.Evidence, proof)
	for _, subject := range view.Subjects {
		if subject.ID != from {
			if subject.ID != link.ToID || subject.Name != "Atlas" {
				t.Fatalf("wrong subject: %+v", subject)
			}
			checkGraphHistoryEvidence(t, e, turnID, subject.Evidence, proof)
		}
	}
}
