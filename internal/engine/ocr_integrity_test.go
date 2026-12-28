package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestOCRRequiresCompleteOutput(t *testing.T) {
	for _, mode := range []string{"length", "max_tokens", "content_filter", "missing", "access", "process", "process-filter"} {
		t.Run(mode, func(t *testing.T) {
			var scans, chat atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				reason := "stop"
				w.Header().Set("Content-Type", "application/json")
				if req.Model == imageOCRModel {
					if scans.Add(1) == 1 {
						switch mode {
						case "access":
							w.WriteHeader(403)
							fmt.Fprint(w, `{"error":{"message":"denied"}}`)
							return
						case "missing":
							reason = ""
						case "process", "process-filter":
						default:
							reason = mode
						}
					}
				} else {
					chat.Add(1)
					reason = "length"
					if mode == "process-filter" {
						reason = "content_filter"
					}
				}
				fmt.Fprintf(w, `{"id":"r","choices":[{"index":0,"message":{"role":"assistant","content":"fragment"},"finish_reason":%q}]}`, reason)
			}))
			defer srv.Close()
			e := imageInputAccount(t, srv.URL+"/v1", true)
			th, err := e.CreateThread("integrity", accountCatalogID, "")
			if err != nil {
				t.Fatal(err)
			}
			img := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
			turn, err := e.StartTurnInput(th.ID, UserInput{Text: "/ocr action", Images: []ImageInput{img, img}})
			if err != nil {
				t.Fatal(err)
			}
			term := waitForTurn(t, e, turn.ID)
			if term.Status != store.TurnError || term.Final != "" {
				t.Errorf("incomplete output accepted: %s %q", term.Status, term.Final)
			}
			if mode == "process-filter" || mode == "content_filter" {
				if term.Error != modelRequestBlocked || e.RetryableFailureID(th.ID, nil) != "" {
					t.Fatalf("blocked output became retryable: %q", term.Error)
				}
				if mode == "content_filter" && (scans.Load() != 1 || chat.Load() != 0) {
					t.Fatal("continued after refusal")
				}
				return
			}
			if mode == "process" {
				if term.Error != "ocr_processing_failed" || chat.Load() != 1 {
					t.Errorf("processing: %q calls=%d", term.Error, chat.Load())
				}
				return
			}
			if chat.Load() != 0 {
				t.Error("processed incomplete input")
			}
			if mode == "access" && (scans.Load() != 1 || term.Error != "ocr_access") {
				t.Errorf("sent %d images; error=%q", scans.Load(), term.Error)
			}
			if mode == "length" {
				events, err := e.store.ListEventsByTurn(th.ID, turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				for _, ev := range events {
					if ev.Kind == KindOCRPage && ev.MessageID == "1/2" && ev.Err == "ocr_incomplete" && ev.Text == "fragment" {
						return
					}
				}
				t.Error("partial page not marked incomplete")
			}
		})
	}
}

func TestOCRProcessingFailureKeepsTextForNextRequest(t *testing.T) {
	var scans, chat atomic.Int32
	var replay atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct{ Model string }
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Error(err)
			return
		}
		if req.Model == imageOCRModel {
			scans.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"r","choices":[{"index":0,"message":{"role":"assistant","content":"page-canary"},"finish_reason":"stop"}]}`)
			return
		}
		if strings.Contains(string(raw), "image_url") {
			t.Error("pixels replayed")
		}
		if chat.Add(1) == 1 {
			w.WriteHeader(400)
			return
		}
		if strings.Contains(string(raw), "follow-up") && strings.Count(string(raw), "page-canary") == 1 {
			replay.Store(true)
		}
		writeCheckedCompletion(w, raw)
	}))
	defer srv.Close()
	e := imageInputAccount(t, srv.URL+"/v1", true)
	th, err := e.CreateThread("replay", accountCatalogID, "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurnInput(th.ID, UserInput{Text: "/ocr action", Images: []ImageInput{{MIME: "image/png", Data: generatedPNG(t)}}})
	if err != nil {
		t.Fatal(err)
	}
	if term := waitForTurn(t, e, turn.ID); term.Error != "ocr_processing_failed" {
		t.Fatal(term.Error)
	}
	next, err := e.StartTurn(th.ID, "follow-up")
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, e, next.ID)
	if !replay.Load() || scans.Load() != 1 {
		t.Fatalf("missing or repeated page on follow-up, scans=%d", scans.Load())
	}
}

func TestStartOCRThreadRejectsInvalidDraftAndKeepsSelection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"r","choices":[{"index":0,"message":{"role":"assistant","content":"page"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	e := imageInputAccount(t, srv.URL+"/v1", true)
	img := ImageInput{MIME: "image/png", Data: generatedPNG(t)}
	in := UserInput{Text: "/ocr", Images: []ImageInput{img}}
	choice := store.ComposerSelection{ProviderID: accountCatalogID, Model: imageConversationModel, ReasoningEffort: "low"}
	for _, tc := range []struct {
		choice store.ComposerSelection
		web    string
		in     UserInput
	}{
		{choice, "", UserInput{Text: "other"}},
		{choice, "", UserInput{Text: "/ocr"}},
		{choice, "", UserInput{Text: "/ocr", Images: []ImageInput{{MIME: "image/png", Data: []byte("bad")}}}},
		{choice, "invalid", in},
		{store.ComposerSelection{ReasoningEffort: "invalid"}, "", in},
		{store.ComposerSelection{ProviderID: accountCatalogID, Model: "absent"}, "", in},
	} {
		if _, err := e.StartOCRThread("", tc.choice, tc.web, tc.in); err == nil {
			t.Fatalf("accepted invalid draft %+v", tc.choice)
		}
	}
	if rows, err := e.store.ListThreads(true, ""); err != nil || len(rows) != 0 {
		t.Fatalf("left %d threads: %v", len(rows), err)
	}
	th, err := e.StartOCRThread("", choice, "local", in)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.store.LatestTurn(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitTurn(t, e, turn.ID)
	if !turn.OCRCommand || turn.ReasoningEffort != "low" || turn.ProviderID != accountCatalogID || th.WebExecution != "local" {
		t.Fatal("lost draft selection")
	}
}
