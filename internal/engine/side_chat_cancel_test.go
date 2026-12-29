package engine

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"gorm.io/gorm"
)

func TestCancelledSideChatDoesNotPersistACompletedAnswer(t *testing.T) {
	const question = "What remains after this cancellation?"
	const answer = "The cancelled answer must not enter history."
	e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
	})
	thread, err := e.CreateThread("cancelled side chat", "", "")
	if err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var paused atomic.Bool
	callback := "sidechat:pause-before-history-write"
	if err := e.store.DB().Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "threads" {
			return
		}
		// Snapshot reads select a bounded column list. The history write
		// reloads the full conversation immediately before persisting.
		if strings.Contains(tx.Statement.SQL.String(), "substr(goal") {
			return
		}
		if !paused.CompareAndSwap(false, true) {
			return
		}
		close(entered)
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Query().Remove(callback) })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := e.AskSideChat(ctx, thread.ID, SideChatInput{Question: question})
		done <- err
	}()
	waitSideChatResult(t, entered)
	cancel()
	close(release)
	if err := waitSideChatResult(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled side chat returned %v", err)
	}
	saved, err := e.store.SideChatHistory(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 0 {
		t.Fatalf("cancelled side chat persisted %+v", saved)
	}
}

func TestSideChatSaveFailureDoesNotReportSuccess(t *testing.T) {
	const answer = "This answer never reached disk."
	e := newSideChatHTTPEngine(t, config.APIModeChatCompletions, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
	})
	thread, err := e.CreateThread("unsaved side chat", "", "")
	if err != nil {
		t.Fatal(err)
	}
	callback := "sidechat:refuse-history-write"
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "side_chats" {
			tx.AddError(errors.New("side chat store refused"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Create().Remove(callback) })
	if err := e.store.DB().Callback().Update().Before("gorm:update").Register(callback+"-update", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "side_chats" {
			tx.AddError(errors.New("side chat store refused"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.store.DB().Callback().Update().Remove(callback + "-update") })

	got, err := e.AskSideChat(t.Context(), thread.ID, SideChatInput{Question: "Will this persist?"})
	if err == nil || got != "" {
		t.Fatalf("unsaved side chat reported success %q err=%v", got, err)
	}
	saved, histErr := e.store.SideChatHistory(thread.ID)
	if histErr != nil {
		t.Fatal(histErr)
	}
	if len(saved) != 0 {
		t.Fatalf("failed save still persisted %+v", saved)
	}
}
