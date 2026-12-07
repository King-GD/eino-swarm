package speech

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/audioparams"
	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// VoiceLanguage selects a configured voice for the whole playback. The caller
// chooses it before splitting the text so every segment uses the same voice.
type VoiceLanguage string

const (
	VoiceLanguageChinese VoiceLanguage = "zh"
	VoiceLanguageEnglish VoiceLanguage = "en"
)

func (l VoiceLanguage) Valid() bool {
	return l == "" || l == VoiceLanguageChinese || l == VoiceLanguageEnglish
}

func synthesisBody(selected selection, text string, language VoiceLanguage, stream bool) ([]byte, error) {
	if !language.Valid() {
		return nil, failure("speech_invalid_language", http.StatusBadRequest)
	}
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > selected.settings.Limits.ChunkChars {
		return nil, failure("speech_invalid_text", http.StatusBadRequest)
	}
	// The selection passed to the request watcher must retain the saved
	// configuration. The copy here controls only this segment's wire body.
	if language != "" {
		if selected.parameters != nil {
			request, _, err := audioparams.ResolveForSpeechLanguage(selected.audio.Descriptor, selected.audio.Overrides, string(language))
			if err != nil {
				return nil, failure("invalid_audio_parameter", http.StatusConflict)
			}
			selected.parameters = request
		} else if !strings.HasPrefix(selected.target.ID, config.AccountSourcePrefix) {
			out := &selected.settings.Output
			voice := out.VoiceEN
			if language == VoiceLanguageChinese {
				voice = out.VoiceZH
			}
			if voice != "" {
				out.Voice = voice
			}
		}
	}
	raw, err := json.Marshal(speechBody(selected, text, stream))
	if err != nil {
		return nil, failure("speech_invalid_input", http.StatusBadRequest)
	}
	return raw, nil
}
