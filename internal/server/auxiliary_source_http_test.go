package server_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/frontend"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	auxPresetID   = "gateway:fixture-preset"
	auxNativeID   = "gateway:fixture-native"
	auxPresetPath = "/client/desktop/v1"
	auxNativePath = "/client/models/v1/gateway"
)

func auxWAV() []byte {
	// A short PCM WAV needs to decode through the browser's real player.
	data := make([]byte, 44+3200)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 16000)
	binary.LittleEndian.PutUint32(data[28:], 32000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
	return data
}

type auxiliaryGatewayFixture struct {
	presetSpeech atomic.Int32
	nativeSpeech atomic.Int32
}

func (f *auxiliaryGatewayFixture) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.URL.Path == "/personal/chat/completions" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "" {
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		slashReply(w, false, map[string]any{"role": "assistant", "content": body.Model}, "stop")
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-device" {
		t.Errorf("unexpected gateway request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	native := strings.HasPrefix(r.URL.Path, auxNativePath+"/")
	prefix := auxPresetPath
	if native {
		prefix = auxNativePath
	}
	rolePath := strings.TrimPrefix(r.URL.Path, prefix)
	switch rolePath {
	case "/audio/speech", "/audio/transcriptions":
		input := rolePath == "/audio/transcriptions"
		var want string
		if input {
			want = "transcription"
			if native {
				want = "direct-asr"
			}
			if err := r.ParseMultipartForm(64 << 10); err != nil {
				t.Errorf("speech fixture multipart: %v", err)
				w.WriteHeader(400)
				return
			}
			defer func() {
				if err := r.MultipartForm.RemoveAll(); err != nil {
					t.Errorf("clean up speech fixture multipart: %v", err)
				}
			}()
			if r.FormValue("model") != want {
				t.Errorf("ASR %s model=%q want %q", prefix, r.FormValue("model"), want)
			}
		} else {
			want = "speech"
			if native {
				want = "direct-voice"
			}
			var body struct{ Model, Input string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != want || body.Input == "" {
				t.Errorf("TTS %s model=%q want %q err=%v", prefix, body.Model, want, err)
			}
			if !native {
				f.presetSpeech.Add(1)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if !native {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = io.WriteString(w, "{\"error\":{\"code\":\"insufficient_balance\"}}")
			return
		}
		if input {
			_, _ = io.WriteString(w, "{\"text\":\"native transcription\"}")
			return
		}
		if f.nativeSpeech.Add(1) > 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, "{\"error\":{\"code\":\"usage_quota_exceeded\"}}")
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(auxWAV())
	case "/chat/completions", "/translations", "/naming":
		var body struct {
			Model  string
			Stream bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("chat fixture request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var answer string
		switch {
		case !native && rolePath == "/translations" && body.Model == "translation":
			answer = "Preset translation"
		case native && rolePath == "/chat/completions" && body.Model == "direct-translate":
			answer = "Native translation"
		case !native && rolePath == "/naming" && body.Model == "title":
			answer = "Preset title"
		case native && rolePath == "/chat/completions" && body.Model == "direct-title":
			answer = "Native title"
		case rolePath == "/chat/completions" && body.Model == "conversation" && !native,
			rolePath == "/chat/completions" && body.Model == "direct-chat" && native:
			answer = "The answer is ready to read aloud."
		default:
			t.Errorf("unexpected chat fixture route %s model %q", r.URL.Path, body.Model)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		slashReply(w, body.Stream, map[string]any{"role": "assistant", "content": answer}, "stop")
	case "/decisions":
		var input struct{ Model string }
		want, probability := "decisions", 0.25
		if native {
			want, probability = "direct-decision", 0.75
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != want {
			t.Errorf("decision %s model=%q want %q err=%v", prefix, input.Model, want, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": []any{map[string]any{"name": "proceed", "probability": probability}}})
	default:
		t.Errorf("unexpected auxiliary fixture route %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func auxiliaryHTTP(t *testing.T) (*server.Server, *engine.Engine, *auxiliaryGatewayFixture) {
	t.Helper()
	fixture := &auxiliaryGatewayFixture{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fixture.serve(t, w, r) }))
	t.Cleanup(upstream.Close)
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(c *config.Config) error {
		c.Product.Mode = config.ProductModeLocal
		c.UI.WelcomeDismissed = true
		c.Swarm.SelectionTranslation = true
		row := &c.Models.Providers[0]
		row.BaseURL, row.APIKey, row.Model = upstream.URL+"/personal", "", "own-chat"
		c.Speech.Output.Enabled = true
		c.Speech.Output.Format = "wav"
		c.Speech.Input.Enabled = true
		c.Models.Bindings = map[string]map[string]config.ModelRef{
			config.ProductModeLocal: {
				"conversation": {ProviderID: auxPresetID, Model: "conversation"},
				"speech":       {ProviderID: auxPresetID, Model: "speech"},
			},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	makeSource := func(id, prefix, group string, defaults map[string]string) *provider.AccountSource {
		t.Helper()
		catalog := provider.Catalog{Types: map[string]string{}}
		caps := map[string]provider.RoleCapability{}
		for role, model := range defaults {
			kind, endpoint := "chat", "chat_completions"
			switch role {
			case "speech":
				kind, endpoint = role, "audio_speech"
			case "transcription":
				kind, endpoint = role, "audio_transcriptions"
			case "decisions":
				kind, endpoint = role, role
			}
			catalog.Names = append(catalog.Names, model)
			catalog.Types[model] = kind
			caps[role] = provider.RoleCapability{Supported: true, Available: true, Configurable: true, Endpoints: []string{endpoint}}
		}
		value, err := provider.NewAccountSource(id, group, upstream.URL+prefix, "fixture-device", catalog)
		if err != nil {
			t.Fatal(err)
		}
		value.SetCatalogGroup(group)
		value.SetModelPolicy(true, defaults)
		if id == auxPresetID {
			// A legacy fixed desktop preset has exclusive naming and translation routes.
			value.SetRoles([]provider.AccountRole{
				{ID: "speech", Enabled: true}, {ID: "transcription", Enabled: true}, {ID: "title", Enabled: true},
				{ID: "translation", Enabled: true}, {ID: "decisions", Enabled: true},
			})
		} else {
			value.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: caps})
		}
		return value
	}
	preset := makeSource(auxPresetID, auxPresetPath, "third_party", map[string]string{
		"conversation": "conversation", "title": "title", "translation": "translation", "speech": "speech", "transcription": "transcription", "decisions": "decisions",
	})
	native := makeSource(auxNativeID, auxNativePath, "original", map[string]string{
		"conversation": "direct-chat", "title": "direct-title", "compact": "direct-compact", "translation": "direct-translate", "speech": "direct-voice", "transcription": "direct-asr", "decisions": "direct-decision",
	})
	pool := provider.New(cfg)
	pool.SetAccountSource(preset)
	pool.SetLocalAccountSources([]*provider.AccountSource{preset, native})
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(cfg, st, pool, logger)
	t.Cleanup(eng.Shutdown)
	app, err := server.New(server.Options{Engine: eng, Logger: logger, Assets: frontend.Assets(), Mode: server.ModeWeb})
	if err != nil {
		t.Fatal(err)
	}
	return app, eng, fixture
}

func TestConversationSpeechSwitchKeepsBillingAndParametersOnTheSelectedSource(t *testing.T) {
	app, _, fixture := auxiliaryHTTP(t)
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()
	h := &harness{t: t, srv: ts}
	row := h.json("POST", "/api/threads", map[string]string{"title": "Fixture", "provider_id": auxPresetID}, http.StatusCreated)
	id := row["thread"].(map[string]any)["id"].(string)
	route := func(action, providerID string) string {
		query := url.Values{"thread_id": {id}, "provider_id": {providerID}}
		return "/api/audio/" + action + "?" + query.Encode()
	}
	body := map[string]string{"text": "A reply to read aloud"}
	h.json("POST", route("speech", auxPresetID), body, http.StatusPaymentRequired)
	h.json("PATCH", "/api/threads/"+id, map[string]string{"provider_id": auxNativeID, "model": "direct-chat"}, http.StatusOK)
	h.json("POST", route("speech", auxPresetID), body, http.StatusConflict)
	resp := h.do("POST", route("speech", auxNativeID), body)
	audio, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || !bytes.Equal(audio, auxWAV()) {
		t.Fatalf("native speech HTTP %d, got %d audio bytes, err=%v", resp.StatusCode, len(audio), err)
	}
	h.json("POST", route("speech", auxNativeID), body, http.StatusTooManyRequests)
	for _, target := range []struct {
		id, model, text string
		status          int
	}{
		{auxNativeID, "direct-chat", "native transcription", http.StatusOK},
		{auxPresetID, "conversation", "", http.StatusPaymentRequired},
	} {
		h.json("PATCH", "/api/threads/"+id, map[string]string{"provider_id": target.id, "model": target.model}, http.StatusOK)
		wave, media := voiceRequestBody(t, 1, 0, "audio/wav", auxWAV())
		req, err := http.NewRequest("POST", ts.URL+route("transcriptions", target.id), bytes.NewReader(wave))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", media)
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct{ Text string }
		err = json.NewDecoder(res.Body).Decode(&parsed)
		res.Body.Close()
		if err != nil || res.StatusCode != target.status || parsed.Text != target.text {
			t.Fatalf("ASR on %s: status=%d text=%q err=%v", target.id, res.StatusCode, parsed.Text, err)
		}
	}
	if fixture.presetSpeech.Load() != 1 || fixture.nativeSpeech.Load() != 2 {
		t.Fatalf("unexpected source fallback: preset=%d native=%d", fixture.presetSpeech.Load(), fixture.nativeSpeech.Load())
	}
	translate := func(want string) {
		t.Helper()
		reply := h.json("POST", "/api/threads/"+id+"/translation", map[string]string{"text": "Text to translate"}, http.StatusOK)
		if reply["text"] != want {
			t.Fatalf("translation = %v, want %q", reply, want)
		}
	}
	translate("Preset translation")
	h.json("PATCH", "/api/threads/"+id, map[string]string{"provider_id": auxNativeID, "model": "direct-chat"}, http.StatusOK)
	translate("Native translation")
}

func TestAuxiliarySourceBrowserFixture(t *testing.T) {
	address := os.Getenv("ZWAI_AUXILIARY_SOURCE_BROWSER")
	if address == "" {
		t.Skip("browser fixture was not requested")
	}
	if host, _, err := net.SplitHostPort(address); err != nil || host != "127.0.0.1" {
		t.Fatal("browser fixture requires loopback")
	}
	if frontend.Assets() == nil {
		t.Fatal("build the frontend before running the browser fixture")
	}
	app, eng, _ := auxiliaryHTTP(t)
	thread, err := eng.CreateThread("Completed reply", auxPresetID, "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, ProviderID: auxPresetID, Model: "conversation", Status: store.TurnDone}
	if err := eng.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := eng.Store().AppendMessages(thread.ID, turn.ID, []store.Message{
		{Role: "assistant", Content: "The answer is ready to read aloud."},
	}); err != nil {
		t.Fatal(err)
	}
	if err := eng.Store().AppendEvent(&store.Event{
		ThreadID: thread.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: "agent_message",
		Text: "The answer is ready to read aloud.",
	}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		_ = srv.Close()
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		cancel()
		<-done
		t.Fatal(err)
	}
	<-done
}

// The local conversation binding must never stand in for an explicit translator.
func TestLocalConversationUsesSignedInTranslationDefault(t *testing.T) {
	app, eng, _ := auxiliaryHTTP(t)
	var localCalls atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localCalls.Add(1)
		var input struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		slashReply(w, false, map[string]any{"role": "assistant", "content": input.Model}, "stop")
	}))
	defer local.Close()
	var personal string
	if err := eng.Config().Update(func(c *config.Config) error {
		row := &c.Models.Providers[0]
		row.Model, row.BaseURL, row.APIKey = "own-chat", local.URL, ""
		personal = row.ID
		c.Models.Bindings[config.ProductModeLocal]["conversation"] = config.ModelRef{ProviderID: personal, Model: row.Model}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(app.Handler())
	defer ts.Close()
	h := &harness{t: t, srv: ts}
	thread := h.json("POST", "/api/threads", map[string]string{"title": "Local", "provider_id": personal, "model": "own-chat"}, http.StatusCreated)["thread"].(map[string]any)
	path := "/api/threads/" + thread["id"].(string) + "/translation"
	translate := func(want string, localCount int32) {
		t.Helper()
		got := h.json("POST", path, map[string]string{"text": "input", "translation_mode": "bilingual"}, http.StatusOK)
		if got["text"] != want || localCalls.Load() != localCount {
			t.Fatalf("translation=%v local calls=%d, want %q and %d", got, localCalls.Load(), want, localCount)
		}
	}
	translate("Native translation", 0)
	phone := remote.Handle(eng, config.RemoteConfig{}, remote.Request{ID: "selected", Op: remote.OpTranslateSelection, ThreadID: thread["id"].(string), Text: "source", TranslationMode: "bilingual"}, "relay", "paired")
	if !phone.OK || phone.Translation != "Native translation" || localCalls.Load() != 0 {
		t.Fatalf("paired translation = %q, code = %q", phone.Translation, phone.Code)
	}
	for _, url := range []string{"/api/meta", "/api/settings"} {
		view := h.json("GET", url, nil, http.StatusOK)
		if url == "/api/settings" {
			view = view["settings"].(map[string]any)
		}
		policy := view["model_policy"].(map[string]any)
		defaults, _ := policy["defaults"].(map[string]any)
		ref, _ := defaults["translation"].(map[string]any)
		if ref["model"] != "direct-translate" || ref["provider_id"] != auxNativeID {
			t.Fatalf("translation default on %s: %v", url, ref)
		}
	}
	pin := func(model string) {
		t.Helper()
		if err := eng.Config().Update(func(c *config.Config) error {
			bindings := c.Models.Bindings[config.ProductModeLocal]
			if model == "" {
				delete(bindings, "translation")
			} else {
				bindings["translation"] = config.ModelRef{ProviderID: personal, Model: model}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	pin("own-translation")
	translate("own-translation", 1)
	pin("")
	translate("Native translation", 1)
	eng.Providers().SetAccountSource(nil)
	translate("own-chat", 2)
}
