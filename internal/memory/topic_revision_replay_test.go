package memory

import (
	"encoding/json"
	"os"
	"testing"
	"unicode/utf8"
)

// Keep the prior query independent of later wording. No assertion, log or
// diagnostic in this private transfer may contain either version's body.
func TestHistoricalTopicRevisionLookup(t *testing.T) {
	file := os.Getenv("ZWAI_TOPIC_NOTES")
	if file == "" {
		t.Skip("needs the private calibration chains")
	}
	var corpus struct {
		Cases []struct {
			Steps []struct{ Before, After string }
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(raw, &corpus) != nil || len(corpus.Cases) == 0 {
		t.Fatal("invalid topic transfer")
	}
	var attempts, hits, chars, missChars int
	for _, chain := range corpus.Cases {
		s := New(t.TempDir(), 6000)
		reader := NewTopicTool(s, nil)
		if len(chain.Steps) == 0 {
			t.Fatal("short chain")
		}
		if initial := chain.Steps[0].Before; initial != "" {
			if _, err := s.Overwrite(initial); err != nil {
				t.Fatal("initial note")
			}
		}
		var id string
		for i, step := range chain.Steps {
			if i > 0 && (chain.Steps[i-1].After != step.Before || step.Before == step.After) {
				t.Fatal("broken change pair")
			}
			d := beginHistory(t, s)
			before, err := d.Store.Read()
			if err != nil {
				t.Fatal("missing note")
			}
			action := "replace"
			if step.Before == "" {
				action = "add"
				_, _, err = d.Store.Add(step.After)
			} else {
				_, err = d.Store.Replace(step.Before, step.After)
			}
			if err != nil {
				t.Fatal("draft failed")
			}
			d.BindReview(before, []NoteSource{historySource(i + 1)}, action)
			after, changed, err := d.Commit()
			if err != nil || !changed || len(after.Records) != 1 || after.Text != step.After {
				t.Fatal("publication failed")
			}
			if i == 0 {
				id = after.Records[0].ID
				continue
			}
			attempts++
			for _, miss := range []bool{false, true} {
				q := step.Before
				if miss {
					q += " [unrecorded variant]"
				}
				result, err := reader.InvokableRun(t.Context(), marshal(map[string]string{"query": q}))
				var page topicPage
				if err != nil || json.Unmarshal([]byte(result), &page) != nil || !page.Success || page.Next != "" {
					t.Fatal("read failed")
				}
				if miss {
					missChars += utf8.RuneCountInString(result)
					if len(page.Items) != 0 {
						t.Fatal("unrecorded match")
					}
					continue
				}
				chars += utf8.RuneCountInString(result)
				if len(page.Items) == 0 {
					continue
				}
				row := page.Items[0]
				if len(page.Items) != 1 || row.Source != MemoryFile || !row.Previous || row.ID != id || row.Text != step.After || row.Rev != noteFingerprint(step.After) {
					t.Fatal("wrong attribution")
				}
				hits++
			}
		}
	}
	t.Logf("chains=%d attempts=%d current=%d chars=%d negative_chars=%d", len(corpus.Cases), attempts, hits, chars, missChars)
	if hits != attempts {
		t.Errorf("missed %d current revisions", attempts-hits)
	}
}
