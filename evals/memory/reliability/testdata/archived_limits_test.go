package config

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// Read only the original case data. The two durations are computed by
// the archived config package, without opening a provider connection.
func TestArchivedRequestLimits(t *testing.T) {
	raw, err := os.ReadFile("limits_input.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]int
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	var limits [][2]int
	for _, row := range rows {
		if len(row) != 6 {
			t.Fatal("incomplete limits input")
		}
		// An unset field has the zero value in a fresh provider.
		local := ModelTimeoutConfig{FirstByteTimeoutSeconds: row[0], StreamIdleTimeoutSeconds: row[1]}
		p := local.Apply(Provider{FirstByteTimeoutSeconds: row[2], TimeoutSeconds: row[3]})
		limits = append(limits, [2]int{int(p.FirstByteTimeout() / time.Second), int(p.Timeout() / time.Second)})
	}
	out, err := json.Marshal(limits)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("limits_output.json", out, 0600); err != nil {
		t.Fatal(err)
	}
}
