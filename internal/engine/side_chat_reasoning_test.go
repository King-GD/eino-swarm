package engine

import (
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestSideChatReasoningDefaultUsesAdvertisedThinkingOff(t *testing.T) {
	available := []string{config.ReasoningNone, config.ReasoningLow, config.ReasoningMedium, config.ReasoningHigh}
	for _, tt := range []struct {
		name                   string
		advertised             []string
		stored, active, global string
		want                   string
	}{
		{name: "advertised thinking off", advertised: available, want: config.ReasoningNone},
		{name: "explicit task effort", advertised: available, stored: config.ReasoningLow, want: config.ReasoningLow},
		{name: "explicit active effort", advertised: available, stored: config.ReasoningLow, active: config.ReasoningHigh, want: config.ReasoningHigh},
		{name: "global default", advertised: available, global: config.ReasoningMedium, want: config.ReasoningMedium},
		{name: "unadvertised model"},
		{name: "off not available", advertised: []string{config.ReasoningHigh}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const answer = "The notes describe both parts."
			requests := make(chan sideChatWireRequest, 4)
			e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
				requests <- req
				if len(req.Tools) != 0 {
					writeSideToolCalls(w, req.Stream, sideFixtureCall("call_parts", sideChatSearchTool, `{"query":"recorded parts"}`))
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
			})
			prov := &e.cfg.Models.Providers[0]
			if tt.advertised != nil {
				prov.ModelReasoningEfforts = map[string][]string{prov.Model: tt.advertised}
			}
			e.cfg.Swarm.DefaultReasoningEffort = tt.global
			thread, err := e.CreateThread("Recorded parts", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.store.UpdateThread(thread.ID, map[string]any{"reasoning_effort": tt.stored}); err != nil {
				t.Fatal(err)
			}
			if tt.active != "" {
				turn := &store.Turn{ThreadID: thread.ID, Status: store.TurnRunning, ProviderID: prov.ID, Model: prov.Model, ReasoningEffort: tt.active}
				if err := e.store.CreateTurn(turn); err != nil {
					t.Fatal(err)
				}
			}
			out, err := e.AskSideChat(t.Context(), thread.ID, SideChatInput{Question: "Which parts were recorded?"})
			if err != nil || out != answer {
				t.Fatalf("answer=%q err=%v", out, err)
			}
			for _, phase := range []string{"lookup", "answer"} {
				got := waitSideChatResult(t, requests).ReasoningEffort
				if tt.want == "" {
					if got != nil {
						t.Fatalf("%s sent an effort for an inherited model without advertised thinking off: %q", phase, *got)
					}
				} else if got == nil || *got != tt.want {
					t.Fatalf("%s did not send reasoning_effort=%q", phase, tt.want)
				}
			}
			assertSideChatNoMoreRequests(t, requests)
		})
	}
}
