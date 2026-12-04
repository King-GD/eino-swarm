package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestGraphSemanticPlansLargePacketsWithoutDroppingTheirEvidence(t *testing.T) {
	const marker = "fixture_payload_should_not_appear_in_a_phase_receipt"
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 || req.MaxTokens != 2*graphSemanticTokens {
			t.Errorf("large source must start alone using the available output headroom: sources=%d, tokens=%d", len(sources), req.MaxTokens)
			http.Error(w, "wrong planned packet", http.StatusBadRequest)
			return
		}
		if !strings.HasPrefix(sources[0].Text, fmt.Sprintf("Opening observation %d. ", step)) ||
			!slices.ContainsFunc(sources[0].Evidence, func(p graphSemanticPassage) bool {
				return p.Seq == -sources[0].Seq && strings.HasSuffix(p.Text, fmt.Sprintf("Closing limitation %d. %s", step, marker))
			}) {
			t.Errorf("source %d lost its offered opening or final qualification", step)
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{})
	})
	thread, err := e.CreateThread("Inspect two long reports", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		source := saveGraphReplaySource(t, e, thread.ID, "Preserve both ends of the report", store.TurnDone)
		final := fmt.Sprintf("Opening observation %d. %s Closing limitation %d. %s", i, strings.Repeat("文", 3800), i, marker)
		replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: final})
	}
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	calls := readGraphSemanticCalls(t, e, job.ID, marker)
	if finished.Status != store.TurnDone || len(requests.snapshot()) != 2 || len(calls) != 2 {
		t.Fatalf("wanted one extraction per planned packet with no retry: %+v, calls=%+v", finished, calls)
	}
	for _, call := range calls {
		if call.Phase != "extract" || call.Outcome != "received" || call.Finish != "stop" || call.InputBytes < graphSemanticRoomyBytes ||
			call.SystemBytes == 0 || call.MaxOutputTokens != 2*graphSemanticTokens || call.DeadlineMS <= 0 {
			t.Fatalf("phase receipt did not describe the planned call: %+v", call)
		}
	}
}

func TestGraphSemanticDeadlineDoesNotResubmitOrWriteUnreviewedDrafts(t *testing.T) {
	for _, phase := range []string{"extract", "review"} {
		t.Run(phase, func(t *testing.T) {
			const observation = "Birch Studio acquired Cedar Studio."
			var extracts, reviews, cancelled atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req scheduleCompletionRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				currentPhase := "extract"
				if isGraphReviewFixtureRequest(req) {
					currentPhase = "review"
					reviews.Add(1)
				} else {
					extracts.Add(1)
				}
				if currentPhase == phase {
					select {
					case <-r.Context().Done():
						cancelled.Add(1)
					case <-time.After(5 * time.Second):
						t.Error("expired model phase left its HTTP request running")
					}
					return
				}
				var sources []graphSemanticSource
				if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 2 {
					http.Error(w, "wrong extraction packet", http.StatusBadRequest)
					return
				}
				graphSemanticFixtureReply(w, req, []graphSemanticProposal{companyGraphFixtureProposal(sources[0].Seq, "Birch Studio", "Cedar Studio")})
			}))
			t.Cleanup(endpoint.Close)
			e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
			thread, err := e.CreateThread("Review reports", "", "")
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				source := saveGraphReplaySource(t, e, thread.ID, "Capture durable work", store.TurnDone)
				replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: observation})
			}
			job := &store.Turn{ThreadID: thread.ID, GraphReplay: true, GraphTools: true}
			if err := e.store.CreateTurn(job); err != nil {
				t.Fatal(err)
			}
			rounds, err := e.store.GraphSemanticRounds(t.Context(), job, swarm.DefaultManagerID, 0, 2, graphSemanticExcerpt)
			if err != nil || len(rounds) != 2 {
				t.Fatalf("load fixture rounds: %+v, %v", rounds, err)
			}
			var sources []graphSemanticSource
			for _, round := range rounds {
				source, err := e.graphSemanticSource(t.Context(), thread.ID, round)
				if err != nil {
					t.Fatal(err)
				}
				sources = append(sources, source)
			}
			builder, err := e.pool.AuxiliaryModelBuilder(t.Context(), e.pool.AccountSourceID(), "fixture-chat", config.DefaultAuxiliaryReasoning, nil)
			if err != nil {
				t.Fatal(err)
			}
			chat := graphSemanticDeadlineFixture{BaseChatModel: builder(swarm.DefaultManagerID, swarm.DefaultManagerID), phase: phase}
			writes, err := e.enrichGraphGroup(t.Context(), job, chat, sources, graphSemanticTokens)
			var incomplete *graphEnrichmentIncomplete
			if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &incomplete) || writes != 0 {
				t.Fatalf("deadline must remain an incomplete graph action: writes=%d, %v", writes, err)
			}
			calls := readGraphSemanticCalls(t, e, job.ID, observation)
			wantReviews := int32(0)
			if phase == "review" {
				wantReviews = 1
			}
			if extracts.Load() != 1 || reviews.Load() != wantReviews || len(calls) != int(1+wantReviews) ||
				calls[len(calls)-1].Phase != phase || calls[len(calls)-1].Outcome != "deadline" {
				t.Fatalf("deadline was hidden or triggered repeat requests: extracts=%d reviews=%d calls=%+v", extracts.Load(), reviews.Load(), calls)
			}
			end := time.Now().Add(time.Second)
			for cancelled.Load() == 0 && time.Now().Before(end) {
				time.Sleep(time.Millisecond)
			}
			if cancelled.Load() != 1 {
				t.Fatal("provider did not observe the one cancelled request")
			}
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			if err != nil || view.Revision != 0 || len(view.Links) > 0 {
				t.Fatalf("deadline wrote an unreviewed relationship: %+v, %v", view, err)
			}
		})
	}
}

type graphSemanticDeadlineFixture struct {
	model.BaseChatModel
	phase string
}

func (m graphSemanticDeadlineFixture) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	currentPhase := "extract"
	if input[0].Content == graphSemanticReviewPrompt {
		currentPhase = "review"
	}
	if currentPhase != m.phase {
		return m.BaseChatModel.Generate(ctx, input, opts...)
	}
	short, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	return m.BaseChatModel.Generate(short, input, opts...)
}

func readGraphSemanticCalls(t *testing.T, e *Engine, turnID, privateMarker string) []graphSemanticCall {
	t.Helper()
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	var calls []graphSemanticCall
	for _, event := range events {
		if event.Kind != KindGraphEnrichmentCall {
			continue
		}
		var call graphSemanticCall
		if json.Unmarshal([]byte(event.Text), &call) != nil || strings.Contains(event.Text, privateMarker) {
			t.Fatal("semantic phase receipt is malformed or exposes source text")
		}
		calls = append(calls, call)
	}
	return calls
}
