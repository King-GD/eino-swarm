package memoryexperiment

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	_ "github.com/glebarez/go-sqlite"
)

func TestObservedSkillIndexCoverage(t *testing.T) {
	dir := os.Getenv("ZWAI_SKILL_STUDY_DIR")
	if dir == "" {
		t.Skip("requires a private snapshot of the data directory")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("supply an absolute data directory")
	}
	bound := func(key string) time.Time {
		t.Helper()
		value, err := time.Parse(time.RFC3339, os.Getenv(key))
		if err != nil {
			t.Fatalf("supply %s in RFC3339 format", key)
		}
		return value.UTC()
	}
	start, end := bound("ZWAI_SKILL_STUDY_START"), bound("ZWAI_SKILL_STUDY_END")
	if !end.After(start) {
		t.Fatal("end must be later than start")
	}
	defaults := config.Default()
	path := filepath.ToSlash(filepath.Join(dir, defaults.DBPath()))
	if path[0] != '/' {
		path = "/" + path
	}
	source := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", source.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), `
		SELECT DISTINCT t.id, t.user_text, t.project_id, e.skill_read
		FROM turns t CROSS JOIN events e
		ON e.thread_id=t.thread_id AND e.turn_id=t.id AND e.kind='tool_result'
		WHERE t.started_at>=? AND t.started_at<? AND t.status='done'
			AND e.skill_read IS NOT NULL AND t.project_id<>''
			AND t.project_id IN (SELECT id FROM projects WHERE memory_enabled)`,
		start.Format(time.DateTime), end.Format(time.DateTime))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	catalogs := make(map[string][]memory.SkillInfo)
	var observed, eligible, baseline, candidate, lost, gained int
	indexMax := defaults.Memory.IndexMax()
	for rows.Next() {
		var turnID, query, projectID, raw string
		if err := rows.Scan(&turnID, &query, &projectID, &raw); err != nil {
			t.Fatal(err)
		}
		var read memory.TaskSkillRead
		if json.Unmarshal([]byte(raw), &read) != nil || read.Catalog != projectID || read.Name == "" {
			continue
		}
		if !filepath.IsLocal(projectID) || filepath.Base(projectID) != projectID || projectID == "." {
			t.Fatal("invalid project in snapshot")
		}
		observed++
		skills, loaded := catalogs[projectID]
		if !loaded {
			projectDir := filepath.Join(dir, defaults.ProjectMemoryDir(projectID))
			skills, err = memory.New(projectDir, defaults.Memory.Limit()).ListSkills()
			if err != nil {
				t.Fatal(err)
			}
			catalogs[projectID] = skills
		}
		match := func(skill memory.SkillInfo) bool {
			return skill.Name == read.Name && skill.ContentDigest == read.Revision
		}
		if len(skills) <= indexMax || !slices.ContainsFunc(skills, match) {
			continue
		}
		eligible++
		ranked, _ := memory.RelevantContext(query, skills, indexMax, memory.Knowledge{}, nil, defaults.Memory.Limit())
		before := slices.ContainsFunc(skills[:indexMax], match)
		after := slices.ContainsFunc(ranked[:indexMax], match)
		if before {
			baseline++
			if !after {
				lost++
			}
		}
		if after {
			candidate++
			if !before {
				gained++
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("observed=%d eligible=%d top=%d baseline=%d candidate=%d gained=%d lost=%d",
		observed, eligible, indexMax, baseline, candidate, gained, lost)
}
