package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/speech"
)

func TestPairedReadAloudUsesTheLanguageVoiceConfiguredOnThePC(t *testing.T) {
	received := make(chan map[string]any, 4)
	wav := audioWAV()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid body", 400)
			return
		}
		received <- body
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(wav)
	}))
	defer upstream.Close()
	e := localVoiceEngine(t, upstream.URL+"/v1")
	if err := e.Config().Update(func(c *config.Config) error {
		c.Speech.Output.Voice = "fallback"
		c.Speech.Output.VoiceZH = "mandarin"
		c.Speech.Output.VoiceEN = "english"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	sendVoice(p, Request{ID: "config", Op: OpSpeechConfig})
	projected := voiceReply(t, replies, "config")
	if !projected.OK || projected.Speech == nil || projected.Speech.Output.VoiceZH != "mandarin" || projected.Speech.Output.VoiceEN != "english" {
		t.Fatalf("paired phone received incorrect language voices: %+v", projected.Speech)
	}

	// Invalid preferences should neither call the service nor occupy its job
	// slot. A corrected request with the same ID remains usable.
	sendVoice(p, Request{ID: "invalid", Op: OpAudioSpeech, AudioID: "chinese", Text: "API", Language: "invalid"})
	if response := voiceReply(t, replies, "invalid"); response.OK || response.Code != "bad_request" {
		t.Fatalf("invalid playback accepted: %+v", response)
	}

	for _, tc := range []struct {
		id, text, voice string
		language        speech.VoiceLanguage
	}{
		{id: "chinese", text: "API", language: "zh", voice: "mandarin"},
		{id: "english", text: "接口", language: "en", voice: "english"},
		{id: "legacy", text: "123", voice: "fallback"},
	} {
		sendVoice(p, Request{ID: "play", Op: OpAudioSpeech, AudioID: tc.id, Text: tc.text, Language: tc.language})
		if response := voiceReply(t, replies, "play"); !response.OK || response.Audio == nil || response.Audio.Size != len(wav) {
			t.Fatalf("playback %s failed: %+v", tc.id, response)
		}
		select {
		case body := <-received:
			if body["voice"] != tc.voice || body["input"] != tc.text || body["language"] != nil {
				t.Fatalf("upstream body for %s = %v", tc.id, body)
			}
		default:
			t.Fatalf("no upstream request for %s", tc.id)
		}
		sendVoice(p, Request{ID: "release", Op: OpAudioCancel, AudioID: tc.id})
		if response := voiceReply(t, replies, "release"); !response.OK {
			t.Fatalf("playback %s did not release: %+v", tc.id, response)
		}
	}
}
