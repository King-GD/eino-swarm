package memory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
)

func TestSkillMaintenanceDoesNotCountAsATaskRead(t *testing.T) {
	const name = "inspect-record"
	s := New(t.TempDir(), 2000)
	skill, err := s.WriteSkill(name, "When checking local records", "Compare record dates.")
	if err != nil {
		t.Fatal(err)
	}
	const args = `{"name":"inspect-record"}`
	for _, inspect := range []tool.BaseTool{InspectTools(s)[0], CatalogTools(s, nil)[0]} {
		result, err := inspect.(tool.InvokableTool).InvokableRun(t.Context(), args)
		if err != nil || !strings.Contains(result, skill.Body) || TaskReadFromResult(result) != nil {
			t.Fatalf("inspection result = %q, %v", result, err)
		}
	}
	got, err := s.ReadSkill(name)
	if err != nil || got.Views != 0 {
		t.Fatalf("maintenance changed usage: %+v, %v", got, err)
	}
	// Both the read-only task tool and the manager's writable tool set must
	// report the catalog that served the same procedure.
	for _, task := range []struct {
		catalog string
		tools   []tool.BaseTool
	}{
		{LibraryID, TaskViewTools(s, LibraryID)},
		{"pj_record", TaskTools(s, "pj_record", false)},
	} {
		found := false
		for _, candidate := range task.tools {
			info, err := candidate.Info(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if info.Name != ToolSkillView {
				continue
			}
			found = true
			result, err := candidate.(tool.InvokableTool).InvokableRun(t.Context(), args)
			var full taskSkillViewResult
			if err != nil || json.Unmarshal([]byte(result), &full) != nil || full.Body != skill.Body {
				t.Fatalf("task result = %q, %v", result, err)
			}
			want := TaskSkillRead{Catalog: task.catalog, Name: name, Revision: skill.ContentDigest}
			if read := TaskReadFromResult(result); read == nil || *read != want {
				t.Fatalf("task read = %+v, want %+v", read, want)
			}
		}
		if !found {
			t.Fatalf("catalog %s has no read tool", task.catalog)
		}
	}
	got, err = s.ReadSkill(name)
	if err != nil || got.Views != 2 || got.ContentDigest != skill.ContentDigest {
		t.Fatalf("task changed content identity or missed use: %+v, %v", got, err)
	}
}

func TestTaskReadReceiptSurvivesClippedBodyButRequiresSuccessfulBoundRead(t *testing.T) {
	digest := SkillDigest("When testing records", "Check the output.")
	valid := `{"task_read":{"catalog":"pj_record","name":"record-check","revision":"` + digest + `"},"success":true,"body":"`
	if got := TaskReadFromResult(valid + strings.Repeat("文", 65_000) + "…"); got == nil || got.Revision != digest {
		t.Fatalf("clipping lost the complete read identity: %+v", got)
	}
	for _, raw := range []string{
		`{"success":true,"name":"record-check","body":"pre-upgrade"}`,
		`{"task_read":{`,
		strings.Replace(valid, `"success":true`, `"success":false`, 1),
		strings.Replace(valid, "pj_record", "", 1),
		strings.Replace(valid, "pj_record", " pj_record", 1),
		strings.Replace(valid, "record-check", "../invalid", 1),
		strings.Replace(valid, digest, "invalid", 1),
		strings.Replace(valid, digest, strings.Repeat("a", 62), 1),
		strings.Replace(valid, "pj_record", strings.Repeat("a", 512), 1),
	} {
		if got := TaskReadFromResult(raw); got != nil {
			t.Errorf("invalid read = %+v from %q", got, raw)
		}
	}
}
