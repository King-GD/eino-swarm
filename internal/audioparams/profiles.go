package audioparams

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// VoiceProfiles are untrusted, optional display hints. A malformed hint must
// neither disable synthesis on older gateways nor introduce a new choice.
type VoiceProfiles map[string]VoiceProfile

type VoiceProfile struct {
	Name   string `json:"name,omitempty"`
	Gender string `json:"gender,omitempty"`
}

func (profiles *VoiceProfiles) UnmarshalJSON(raw []byte) error {
	*profiles = nil
	var rows map[string]json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || len(rows) > 128 {
		return nil
	}
	for id, row := range rows {
		var profile VoiceProfile
		if json.Unmarshal(row, &profile) != nil || profile == (VoiceProfile{}) {
			continue
		}
		if g := profile.Gender; g != "" && g != "male" && g != "female" && g != "neutral" {
			continue
		}
		if name := profile.Name; strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 48 || strings.ContainsFunc(name, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r)
		}) {
			continue
		}
		if *profiles == nil {
			*profiles = make(VoiceProfiles)
		}
		(*profiles)[id] = profile
	}
	return nil
}
