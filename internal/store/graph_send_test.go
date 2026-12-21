package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"gorm.io/gorm"
)

func TestGraphProvenanceScansEachThreadOnce(t *testing.T) {
	f := newGraphFixture(t, false)
	binding := filepath.ToSlash(filepath.Join(t.TempDir(), config.TaskDirectory, f.owner))
	if err := f.s.DB().Model(f.thread).UpdateColumn("task_workspace", binding).Error; err != nil {
		t.Fatal(err)
	}
	work := binding + "/" + config.TaskWork
	for i := range 6 {
		file := fmt.Sprintf("%s/%d/report.txt", work, i)
		if i == 1 {
			processFileReceipt(t, f, "read", `read({"file_path":"1/report.txt"})`, "encoding=utf-8 path=1/report.txt offset=1 limit=1")
		}
		if i == 2 {
			if err := f.s.AppendEvent(&Event{ThreadID: f.owner, TurnID: f.turn.ID, Kind: "user_message", Text: file}); err != nil {
				t.Fatal(err)
			}
		}
		if i < 5 {
			processFileReceipt(t, f, fmt.Sprint(i), `write({})`, fmt.Sprintf("Updated file %s (3 bytes)", file))
		}
	}
	var calls, names int
	count := func(db *gorm.DB) {
		sql := db.Statement.SQL.String()
		if strings.Contains(sql, "SELECT c.text, CASE") {
			calls++
		}
		if strings.Contains(sql, "instr(replace(text") {
			names++
		}
	}
	if err := f.s.DB().Callback().Row().Before("gorm:row").Register("test:count-file-queries", count); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DB().Callback().Query().After("gorm:query").Register("test:count-file-names", count); err != nil {
		t.Fatal(err)
	}
	p := newGraphProcessFiles(f.s.DB())
	for i, want := range []bool{true, false, false, true, true, false} {
		file := fmt.Sprintf("%s/%d/report.txt", work, i)
		if got, err := p.contains(f.owner, file); err != nil || got != want {
			t.Fatalf("file %d: got %v want %v err %v", i, got, want, err)
		}
	}
	if calls != 1 || names != 1 {
		t.Fatalf("receipt scans %d, human scans %d", calls, names)
	}
}

func TestGraphAnchorReadDoesNotQueueConversationCreation(t *testing.T) {
	f := newGraphFixture(t, false)
	entered, release := make(chan struct{}), make(chan struct{})
	if err := f.s.DB().Callback().Row().Before("gorm:row").Register("test:hold-anchor", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "WITH anchors AS") {
			close(entered)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := f.s.GraphReplayAnchor(context.Background(), f.owner, "recorded_with"); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("no anchor query: %v", err)
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("anchor not reached")
	}
	saved := make(chan error, 1)
	go func() { saved <- f.s.CreateThread(&Thread{}) }()
	select {
	case err := <-saved:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("foreground insert waiting behind graph snapshot")
		close(release)
		<-saved
		<-done
		return
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestGraphReaderKeepsTheRightFileReadOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "前台 # 100%.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	th := Thread{}
	if err := s.CreateThread(&th); err != nil {
		t.Fatal(err)
	}
	read := s.graphRead(t.Context())
	if err := read.First(&Thread{}, "id = ?", th.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := read.Exec("DELETE FROM threads").Error; err == nil {
		t.Fatal("graph reader can write")
	}
	if _, err := s.GetThread(th.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.graphReader.Ping(); err == nil {
		t.Fatal("graph reader remained open")
	}
	m, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.CreateThread(&Thread{}); err != nil {
		t.Fatal(err)
	}
	if err := m.graphRead(t.Context()).First(&Thread{}).Error; err != nil {
		t.Fatal(err)
	}
}
