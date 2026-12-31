package engine

import (
	"strings"
	"testing"
)

func TestVoiceToolSchemaKeepsRequiredConstraints(t *testing.T) {
	for _, bad := range []string{
		`{"type":"object","required":["mode"],"properties":{"mode":{"type":"string","enum":["safe"]}}}`,
		`{"type":"object","required":["input"],"properties":{"input":{"type":"object"}}}`,
		`{"type":"object","required":["input","input"],"properties":{"input":{"type":"string"}}}`,
		`{"type":"object","properties":{},"additionalProperties":true}`,
	} {
		if _, ok := voiceSchema([]byte(bad)); ok {
			t.Errorf("projected %s", bad)
		}
	}
	valid, ok := voiceSchema([]byte(`{"type":"object","properties":{"query":{"type":"string"},"env":{"type":"object"}},"required":["query"]}`))
	if !ok || strings.Contains(string(valid), "env") || !strings.Contains(string(valid), `"additionalProperties":false`) {
		t.Fatal(string(valid))
	}
}
