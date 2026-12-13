package provider

import (
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestMockSelectionTranslatorEchoesOnlyTheSelection(t *testing.T) {
	m := newMockModel("selection-translator")
	for input, want := range map[string]string{
		`{"before":"left", "text":"chosen", "after":"right"}`: "chosen",
		"plain source": "plain source",
	} {
		got, err := m.Generate(t.Context(), []*schema.Message{schema.UserMessage(input)})
		if err != nil || got.Content != want {
			t.Fatalf("selection echo = %v, %v", got, err)
		}
	}
}
