package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestQueuedTurnCommitsTheCurrentFirstRequestAndItsOwnership(t *testing.T) {
	s := open(t)
	thread := &Thread{Title: "Queued input admission"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	if first, err := s.FirstFollowup(thread.ID); first != nil || err != nil {
		t.Fatalf("empty queue: %+v, %v", first, err)
	}
	source := &Turn{ThreadID: thread.ID}
	if err := s.CreateTurn(source); err != nil {
		t.Fatal(err)
	}
	upload := Attachment{ThreadID: thread.ID, RelPath: "uploads/evidence.txt"}
	if err := s.AddAttachment(&upload); err != nil {
		t.Fatal(err)
	}
	first, err := s.EnqueueFollowup(thread.ID, "First request")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.EnqueueFollowup(thread.ID, "Second request")
	if err != nil {
		t.Fatal(err)
	}
	input := Message{Role: "user", Content: second.Text, Source: MessageSourceHuman}
	try := func(item *Followup, oldest bool, files []Attachment, owner string) (*Turn, []Event, error) {
		t.Helper()
		turn := &Turn{ThreadID: thread.ID, UserText: input.Content}
		event, err := s.CreateAdmittedTurn(t.Context(), TurnAdmission{
			Turn: turn, Input: input, Attachments: files, Followup: item, FirstFollowup: oldest, InheritedFrom: owner,
		})
		return turn, event, err
	}
	foreign := *first
	foreign.ThreadID = "other"
	if _, _, err := try(&foreign, false, nil, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign follow-up was accepted: %v", err)
	}
	if _, _, err := try(second, true, nil, ""); !errors.Is(err, ErrFollowupChanged) {
		t.Fatalf("automatic admission jumped the head: %v", err)
	}
	revised, err := s.RequeueFollowup(thread.ID, first.ID, "Edited first request")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := try(first, false, nil, ""); !errors.Is(err, ErrFollowupChanged) {
		t.Fatalf("stale revision was accepted: %v", err)
	}
	if _, _, err := try(second, true, []Attachment{{RelPath: "uploads/missing"}}, ""); err == nil {
		t.Fatal("missing attachment was accepted")
	}
	if _, event, err := try(second, true, []Attachment{upload}, "missing-source"); event != nil || !errors.Is(err, ErrHistoryRegistryInheritanceInvalid) {
		t.Fatalf("invalid registry inheritance committed: %+v, %v", event, err)
	}
	if first, err := s.FirstFollowup(thread.ID); err != nil || first == nil || first.ID != second.ID || first.Seq != second.Seq {
		t.Fatalf("a failed claim moved the first request: %+v, %v", first, err)
	}
	if turns, err := s.ListTurns(thread.ID); err != nil || len(turns) != 1 || turns[0].ID != source.ID {
		t.Fatalf("failed claims left visible turns: %+v, %v", turns, err)
	}
	if attachments, err := s.ListAttachments(thread.ID); err != nil || len(attachments) != 1 || attachments[0].TurnID != "" {
		t.Fatalf("failed claims bound the upload: %+v, %v", attachments, err)
	}
	turn, events, err := try(second, true, []Attachment{upload}, source.ID)
	if err != nil || len(events) != 1 || events[0].SourceTurnID != source.ID || events[0].TurnID != turn.ID {
		t.Fatalf("complete claim lost its registry lineage: %+v, %v", events, err)
	}
	if messages, err := s.ListMessages(thread.ID); err != nil || len(messages) != 1 || messages[0].TurnID != turn.ID || messages[0].Content != second.Text || messages[0].Source != MessageSourceHuman {
		t.Fatalf("turn was not recoverable from its original input: %+v, %v", messages, err)
	}
	if attachments, err := s.ListAttachments(thread.ID); err != nil || len(attachments) != 1 || attachments[0].TurnID != turn.ID {
		t.Fatalf("the admitted turn lost its upload: %+v, %v", attachments, err)
	}
	if first, err := s.FirstFollowup(thread.ID); err != nil || first == nil || first.ID != revised.ID || first.Text != revised.Text {
		t.Fatalf("admitting one message changed the remaining revision: %+v, %v", first, err)
	}
	if _, _, err := try(second, true, nil, ""); !errors.Is(err, ErrFollowupChanged) {
		t.Fatalf("the same request was admitted again: %v", err)
	}
}

func TestQueuedTurnRefusesStorageThatSkipsItsTurnWrite(t *testing.T) {
	s := open(t)
	thread := &Thread{Title: "Refused queued turn"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	item, err := s.EnqueueFollowup(thread.ID, "Keep this request")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`CREATE TRIGGER skip_queued_turn BEFORE INSERT ON turns BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	admission := TurnAdmission{Turn: &Turn{ThreadID: thread.ID}, Input: Message{Role: "user", Content: item.Text}, Followup: item}
	if event, err := s.CreateAdmittedTurn(t.Context(), admission); event != nil || err == nil || !strings.Contains(err.Error(), "wrote 0 rows") {
		t.Fatalf("a write without a turn was accepted: %+v, %v", event, err)
	}
	if waiting, err := s.GetFollowup(thread.ID, item.ID); err != nil || waiting.Seq != item.Seq {
		t.Fatalf("storage error changed the waiting request: %+v, %v", waiting, err)
	}
	if err := s.db.Migrator().DropTable(&Followup{}); err != nil {
		t.Fatal(err)
	}
	if first, err := s.FirstFollowup(thread.ID); first != nil || err == nil {
		t.Fatalf("unavailable queue looked empty: %+v, %v", first, err)
	}
}

func TestQueuedTurnSurvivesAbruptProcessExit(t *testing.T) {
	const stageEnv = "ZWAI_TEST_QUEUED_TURN_CHILD"
	const pathEnv = "ZWAI_TEST_QUEUED_TURN_DB"
	const threadEnv = "ZWAI_TEST_QUEUED_TURN_THREAD"
	const exitCode = 43
	if stage := os.Getenv(stageEnv); stage != "" {
		s, err := Open(os.Getenv(pathEnv))
		if err != nil {
			t.Fatal(err)
		}
		item, err := s.FirstFollowup(os.Getenv(threadEnv))
		if err != nil || item == nil {
			t.Fatalf("child did not read the waiting request: %+v, %v", item, err)
		}
		if stage == "before-input" {
			if err := s.DB().Callback().Create().Before("gorm:create").Register("abrupt_queue_exit", func(tx *gorm.DB) {
				if tx.Statement.Table == "messages" {
					// The row removal and turn write are inside the transaction.
					// Exit without closing the connection or rolling it back.
					os.Exit(exitCode)
				}
			}); err != nil {
				t.Fatal(err)
			}
		}
		_, err = s.CreateAdmittedTurn(t.Context(), TurnAdmission{
			Turn:     &Turn{ThreadID: item.ThreadID, UserText: item.Text},
			Input:    Message{Role: "user", Content: item.Text, Source: MessageSourceHuman},
			Followup: item, FirstFollowup: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if stage == "after-commit" {
			os.Exit(exitCode)
		}
		t.Fatal("child missed the injected exit")
	}

	for _, stage := range []string{"before-input", "after-commit"} {
		t.Run(stage, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "queue.db")
			s, err := Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			thread := &Thread{Title: "Queue process recovery"}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			item, err := s.EnqueueFollowup(thread.ID, "Resume this request once.")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(t.Context(), executable, "-test.run", "^TestQueuedTurnSurvivesAbruptProcessExit$")
			child.Env = append(os.Environ(), stageEnv+"="+stage, pathEnv+"="+dbPath, threadEnv+"="+thread.ID)
			var exitErr *exec.ExitError
			if raw, err := child.CombinedOutput(); !errors.As(err, &exitErr) || exitErr.ExitCode() != exitCode {
				t.Fatalf("child missed the before/after transaction exit: %v\n%s", err, raw)
			}
			reopened, err := Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			waiting, queueErr := reopened.FirstFollowup(thread.ID)
			turns, turnErr := reopened.ListTurns(thread.ID)
			messages, msgErr := reopened.ListMessages(thread.ID)
			if err := errors.Join(queueErr, turnErr, msgErr); err != nil {
				t.Fatal(err)
			}
			if stage == "before-input" {
				if waiting == nil || waiting.ID != item.ID || waiting.Seq != item.Seq || len(turns) != 0 || len(messages) != 0 {
					t.Fatalf("interrupted transaction left a partial delivery: queue=%+v turns=%+v messages=%+v", waiting, turns, messages)
				}
			} else if waiting != nil || len(turns) != 1 || len(messages) != 1 || turns[0].Status != TurnRunning || messages[0].TurnID != turns[0].ID || messages[0].Content != item.Text {
				t.Fatalf("committed transaction did not retain the queued input for recovery: queue=%+v turns=%+v messages=%+v", waiting, turns, messages)
			}
		})
	}
}
