package speech

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/audioparams"
	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestPersonalReadAloudUsesTheSelectionLanguage(t *testing.T) {
	wav := wavFixture()
	voices := make(chan string, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Voice string `json:"voice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		voices <- body.Voice
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	defer upstream.Close()
	cfg, svc := configuredSpeech(t, upstream.URL+"/v1")
	if err := cfg.Update(func(c *config.Config) error {
		c.Speech.Output.Voice, c.Speech.Output.VoiceZH, c.Speech.Output.VoiceEN = "default", "chinese", "english"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for language, want := range map[VoiceLanguage]string{VoiceLanguageChinese: "chinese", VoiceLanguageEnglish: "english", "": "default"} {
		// A numeric segment does not carry the language of the surrounding text.
		got, err := svc.SynthesizeWithLanguage(t.Context(), "123", language)
		if err != nil || !bytes.Equal(got.Data, wav) {
			t.Fatalf("playback for %q returned %d bytes and %v", language, len(got.Data), err)
		}
		select {
		case voice := <-voices:
			if voice != want {
				t.Fatalf("playback for %q used voice %q, want %q", language, voice, want)
			}
		default:
			t.Fatalf("playback for %q did not contact the service", language)
		}
	}
	if _, err := svc.SynthesizeWithLanguage(t.Context(), "123", "unsupported"); errorCode(err) != "speech_invalid_language" || len(voices) != 0 {
		t.Fatalf("invalid language reached synthesis: %v", err)
	}
}

func TestGatewayReadAloudUsesTheAuthorizedVoiceForEachPlaybackLanguage(t *testing.T) {
	received := make(chan map[string]any, 5)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid body", 400)
			return
		}
		received <- body
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write([]byte{0, 1})
	}))
	defer up.Close()
	cfg, svc, _ := managedAudio(t, up.URL+"/v1")
	scope := svc.Snapshot().Output.Audio.Scope
	chinese, english := "bright", "calm"
	speed := 3.0
	saveVoices := func(en *string) {
		t.Helper()
		if err := cfg.Update(func(c *config.Config) error {
			c.Speech.Output.VoiceZH = "independent-local-voice"
			c.Speech.GatewayParameters = map[string]audioparams.Overrides{
				scope: {VoiceZH: &chinese, VoiceEN: en, Speed: &speed},
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	saveVoices(&english)
	output := svc.Snapshot().Output
	if !output.Ready || output.VoiceZH != "" || output.Audio == nil || output.Audio.Overrides.VoiceZH == nil || *output.Audio.Overrides.VoiceZH != chinese {
		t.Fatalf("gateway projection was not scoped to the authorized model: %+v", output)
	}
	check := func(text string, language VoiceLanguage, voice string, streaming bool) {
		t.Helper()
		if streaming {
			stream, err := svc.SynthesizeStreamWithLanguage(t.Context(), text, language)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Body.Close()
			if _, err := io.ReadAll(stream.Body); err != nil {
				t.Fatal(err)
			}
		} else if _, err := svc.SynthesizeWithLanguage(t.Context(), text, language); err != nil {
			t.Fatal(err)
		}
		select {
		case body := <-received:
			voiceField := 0
			if voice != "" {
				voiceField = 1
			}
			if len(body) != 3+voiceField || body["input"] != text || body["model"] != "speech" || body["speed"] != speed {
				t.Fatalf("unexpected gateway request for %q: %v", language, body)
			}
			got, present := body["voice"]
			if (voice != "" && got != voice) || (voice == "" && present) {
				t.Fatalf("voice for %q = %v, want %q: %v", language, got, voice, body)
			}
		default:
			t.Fatal("synthesis did not reach the gateway")
		}
	}
	check("API", "zh", chinese, true)
	check("接口", "en", english, false)
	check("API", "", "", true)
	saveVoices(nil)
	check("API", "en", "", false)
}

func TestLocalizedSpeechRefusesAChoiceOutsideTheResolvedContract(t *testing.T) {
	cfg, svc, _ := managedAudio(t, "https://unused.invalid/v1")
	selected, err := svc.selectTarget(cfg.Snapshot(), false)
	if err != nil {
		t.Fatal(err)
	}
	invalid := "missing"
	selected.audio.Overrides.VoiceEN = &invalid
	if _, err := synthesisBody(selected, "test", "en", false); errorCode(err) != "invalid_audio_parameter" {
		t.Fatalf("invalid selection got through request assembly: %v", err)
	}
}
