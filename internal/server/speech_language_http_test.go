package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestReadAloudUsesSavedLanguageVoiceInBufferedAndStreamingRequests(t *testing.T) {
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x01")
	pcm := []byte{0, 1}
	bodies := make(chan map[string]any, 12)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid body", 400)
			return
		}
		bodies <- body
		if body["response_format"] == "pcm" {
			w.Header().Set("Content-Type", "audio/pcm")
			_, _ = w.Write(pcm)
		} else {
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(wav)
		}
	}))
	defer upstream.Close()
	h := newHarness(t)
	output := map[string]any{
		"enabled": true, "source": "custom", "base_url": upstream.URL + "/v1", "model": "speaker",
		"voice": "base-voice", "voice_zh": "mandarin-voice", "voice_en": "english-voice", "format": "wav",
	}
	save := func() {
		t.Helper()
		h.json("PUT", "/api/settings", map[string]any{"speech": map[string]any{"output": output}}, 200)
	}
	save()
	loaded, err := config.Load(h.app.Config.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Speech.Output.VoiceZH != "mandarin-voice" || loaded.Speech.Output.VoiceEN != "english-voice" {
		t.Fatalf("language choices did not survive reload: %+v", loaded.Speech.Output)
	}

	// A renderer built before the language controls were added omits both keys.
	delete(output, "voice_zh")
	delete(output, "voice_en")
	save()
	readSaved := h.json("GET", "/api/settings", nil, 200)["settings"].(map[string]any)["speech"].(map[string]any)["output"].(map[string]any)
	if readSaved["voice_zh"] != "mandarin-voice" || readSaved["voice_en"] != "english-voice" {
		t.Fatalf("an older renderer erased the saved voices: %v", readSaved)
	}
	projected := h.json("GET", "/api/meta", nil, 200)["speech"].(map[string]any)["output"].(map[string]any)
	if projected["voice_zh"] != "mandarin-voice" || projected["voice_en"] != "english-voice" {
		t.Fatalf("wrong runtime voice settings: %v", projected)
	}

	checkVoice := func(text, language, voice string, audio []byte) {
		t.Helper()
		payload := map[string]any{"text": text}
		if language != "" {
			payload["language"] = language
		}
		resp := h.do("POST", "/api/audio/speech", payload)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || err != nil || !bytes.Equal(data, audio) {
			t.Fatalf("playback for %q: status=%d body=%q err=%v", language, resp.StatusCode, data, err)
		}
		var body map[string]any
		select {
		case body = <-bodies:
		default:
			t.Fatal("playback did not call the selected service")
		}
		if body["model"] != "speaker" || body["input"] != text {
			t.Fatalf("the speech model or segment changed: %v", body)
		}
		actualVoice, sent := body["voice"]
		if (voice != "" && actualVoice != voice) || (voice == "" && sent) {
			t.Fatalf("voice for %q = %v, want %q: %v", language, actualVoice, voice, body)
		}
		for _, key := range []string{"language", "voice_zh", "voice_en"} {
			if _, sent := body[key]; sent {
				t.Fatalf("the local %s setting leaked to the upstream: %v", key, body)
			}
		}
	}

	// Individual chunks can contain terms in another language. The request's
	// whole-selection classification still chooses the same configured voice.
	checkVoice("API", "zh", "mandarin-voice", wav)
	checkVoice("接口", "en", "english-voice", wav)
	checkVoice("123", "", "base-voice", wav)

	output["format"] = "pcm"
	save()
	checkVoice("接口", "zh", "mandarin-voice", pcm)
	checkVoice("Interface", "en", "english-voice", pcm)
	output["voice_zh"] = ""
	save()
	checkVoice("接口", "zh", "base-voice", pcm)
	output["voice"] = ""
	save()
	checkVoice("接口", "zh", "", pcm)
	checkVoice("Interface", "en", "english-voice", pcm)
	if invalid := h.json("POST", "/api/audio/speech", map[string]any{"text": "interface", "language": "unknown"}, 400); invalid["code"] != "speech_invalid_language" {
		t.Fatalf("invalid language returned %v", invalid)
	}
	select {
	case body := <-bodies:
		t.Fatalf("invalid language reached the upstream: %v", body)
	default:
	}
}
