package memory

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSkillQualityUsesExactRevisionAndPromptIndexWithoutRecordingViews(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if _, err := s.WriteSkill("alpha", "When processing inventory", "1. Write a per-item count."); err != nil {
		t.Fatal(err)
	}
	const body = "限定到源目录，执行导出并核对条目。验证导出条数。若见异常，恢复原值。"
	if _, err := s.WriteSkill("weekly-report", "适用需要导出周报的任务", body); err != nil {
		t.Fatal(err)
	}
	copyName := "weekly-report-copy"
	if err := os.MkdirAll(filepath.Dir(s.skillPath(copyName)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.skillPath(copyName), []byte(renderSkill(copyName, "适用需要导出周报的任务", body, nil)), 0o600); err != nil {
		t.Fatal(err)
	}
	skill, document, err := s.ReadSkillRevision("weekly-report")
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.AssessSkillQuality(skill.Name, 1)
	if err != nil {
		t.Fatal(err)
	}
	if q.Name != skill.Name || q.IndexListed || q.IndexChars != skill.IndexChars || q.BodyChars != skill.BodyChars ||
		q.ContentRevision != skill.ContentDigest || q.DocumentSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(document))) ||
		len(q.Overlap) != 1 || q.Overlap[0].Name != copyName {
		t.Fatalf("quality used the wrong catalog or revision: %+v", q)
	}
	for _, observation := range q.Observations {
		if !observation.Found || observation.Location == "body" && observation.Line != 1 {
			t.Fatalf("short paragraph lost evidence: %+v", observation)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.skillPath(skill.Name)), SkillUsageFile)); !os.IsNotExist(err) {
		t.Fatalf("assessment wrote usage: %v", err)
	}
	if q, err := s.AssessSkillQuality(skill.Name, 0); err != nil || !q.IndexListed {
		t.Fatalf("unlimited index should list %s: %+v, %v", skill.Name, q, err)
	}
}

func TestSkillQualityTreatsCodeFenceTextAsProcedureData(t *testing.T) {
	skill := Skill{Body: "When changing layouts\n\n````markdown\n```\nverify and retry\n```\n````\n~~~text\nfailed\n~~~\nRead the layout."}
	observations := skillObservations(skill)
	if observations[0].Line != 1 || observations[0].Location != "body" || observations[1].Line != 11 ||
		observations[2].Found || observations[3].Found {
		t.Fatalf("markers must point to prose instead of fenced data: %+v", observations)
	}
}

func TestSkillQualityRefusesUnavailableAndInvalidSkills(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if _, err := s.AssessSkillQuality("../elsewhere", 1); !errors.Is(err, ErrBadName) {
		t.Fatalf("wrong bad-name error: %v", err)
	}
	if _, err := s.AssessSkillQuality("missing", 1); !errors.Is(err, ErrSkillRevisionConflict) {
		t.Fatalf("wrong unavailable revision error: %v", err)
	}
}
