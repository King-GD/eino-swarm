package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
)

func TestInspectReportsCatalogEvidence(t *testing.T) {
	dir := t.TempDir()
	store := memory.New(dir, 1000)
	skill, err := store.WriteSkill("rollup", "When reconciling a report", "Read the rows and verify the total.")
	if err != nil {
		t.Fatal(err)
	}
	_, document, err := store.ReadSkillRevision(skill.Name)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if status := runCLI([]string{"--memory-dir", dir, "rollup"}, &out, &errOut); status != 0 {
		t.Fatalf("unexpected status %d: %s", status, &errOut)
	}
	var result memory.SkillQuality
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Name != skill.Name || !result.IndexListed ||
		result.ContentRevision != skill.ContentDigest || result.DocumentSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(document))) {
		t.Fatalf("unexpected result %+v: %v", result, err)
	}
}

func TestInspectRejectsInvalidInputs(t *testing.T) {
	for _, args := range [][]string{{"--unknown"}, {}, {"--memory-dir", filepath.Join(t.TempDir(), "absent"), "rollup"}} {
		var out, errOut bytes.Buffer
		if status := runCLI(args, &out, &errOut); status != 1 || out.Len() != 0 || errOut.Len() == 0 {
			t.Fatalf("expected refusal for %v: %d, %s, %s", args, status, &out, &errOut)
		}
	}
}
