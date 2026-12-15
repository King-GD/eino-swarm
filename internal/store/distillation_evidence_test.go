package store

import (
	"errors"
	"strings"
	"testing"
)

// Full-text reads expose only a window. A refusal in a different window
// must still exclude the record, even when resuming an older checkpoint.
func TestDistillationCannotTurnARefusedOperationIntoEvidenceOnResume(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	project := Project{Name: "Observations"}
	if err := st.CreateProject(&project); err != nil {
		t.Fatal(err)
	}
	th := Thread{ProjectID: project.ID}
	if err := st.CreateThread(&th); err != nil {
		t.Fatal(err)
	}
	tr := Turn{ThreadID: th.ID, Status: TurnDone}
	if err := st.CreateTurn(&tr); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 72<<10)
	bodies := []string{
		"\u3000\tERROR: unavailable", "error: incomplete receipt " + pad,
		`{"result":"` + pad + `","status":"denied","status":"done"}`,
		`{"output":"` + pad + `","exIT_code":-2}`,
		`{"OK":false,"output":"` + pad + `"}`,
		`{"output":"` + pad + `","error":{"kind":"unknown"}}`,
		`{"ok":false,"truncated":`, `{"\u006fk":false}`, `{"isError":true}`,
		`{"done":false}`, `{"completed":false}`, `{"is_error":true}`, `{"Failed":true}`, `{"SUCCESS":false}`,
		`{"exit_status":1}`, `{"error":[]}`, `{"error":true}`, `{"error":"unavailable"}`,
		`{"status":" In Progress "}`, `{"status":"TIMED-OUT"}`, `{"status":"\u3000rejected\u3000"}`,
		`{"error":false,"ok":true,"output":{"success":false}}`,
		`{"status":"done","output":"` + pad + `","exit_code":0,"error":null}`,
		`{"rows":[{"error":"pending"}],"error":0}`, `{"error":"","exit_status":"non-numeric"}`,
		`{"status":200,"error":false}`, `[{"failed":true}]`, `{"value":"{\"ok\":false}"}`, "{example}",
		"{plain " + pad, `{"payload":"` + pad + `","ok":false, "missing":`,
		`{"err":true,"value":null,"status":"done","exit_code":0,"error":""}`,
		"Observed: error: unavailable", "Successful " + pad + " error: skipped",
	}
	for _, status := range unfinishedToolStatuses {
		bodies = append(bodies, `{"status":"`+status+`","status":"complete"}`)
	}
	ids := make([]uint, len(bodies))
	for i, body := range bodies {
		ev := Event{ThreadID: th.ID, TurnID: tr.ID, Kind: "tool_result", Text: body}
		if err := st.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		ids[i] = ev.ID
	}
	job := ProjectDistillation{ProjectID: project.ID, ID: "full", State: "running"}
	_, err := st.StartDistillationQueue(ctx, job, "", func(int) ([]byte, error) { return []byte(`{"state":"running"}`), nil })
	if err != nil {
		t.Fatal(err)
	}
	for i, body := range bodies {
		for _, offset := range []int{0, len(body) / 2} {
			part, err := st.ReadDistillationText(ctx, job.ID, ids[i], offset, 7)
			if ToolResultCannotSettle(body) {
				if !errors.Is(err, ErrHistorySourceUnavailable) || part.Text != "" {
					t.Errorf("refusal %d at %d became citable: %v", i, offset, err)
				}
			} else if err != nil || part.Offset != offset || part.TotalBytes != len(body) || part.Text != body[offset:min(offset+7, len(body))] {
				t.Errorf("original source %d changed at %d: %v", i, offset, err)
			}
		}
	}
}
