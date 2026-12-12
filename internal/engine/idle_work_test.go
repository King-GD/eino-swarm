package engine

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/backup"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestIdleSampleCannotOvertakeACompletedAdmission(t *testing.T) {
	e := newTestEngine(t)
	epoch := e.admissionEpoch
	finish, err := e.beginAdmission()
	if err != nil {
		t.Fatal(err)
	}
	finish()
	if e.commitIdleSample(epoch) {
		t.Fatal("an admission that arrived after the idle sample was ignored")
	}
	if !e.CommitIdleShutdown() {
		t.Fatal("a fresh idle observation could not commit")
	}
	if _, err := e.beginAdmission(); !errors.Is(err, ErrEngineStopping) {
		t.Fatalf("committed idle exit admitted work: %v", err)
	}
}

func TestIdleTransferHoldAndCommitAreMutuallyExclusive(t *testing.T) {
	for _, kind := range []string{"backup", "source switch"} {
		t.Run(kind, func(t *testing.T) {
			e := newTestEngine(t)
			hold := e.holdSourceSwitch
			if kind == "backup" {
				hold = func() (func(), error) {
					release, _, err := e.holdBackup(false)
					return release, err
				}
			}
			epoch := e.admissionEpoch
			release, err := hold()
			if err != nil {
				t.Fatal(err)
			}
			if e.ActiveWork() != 1 || e.CommitIdleShutdown() {
				release()
				t.Fatal("the unheld data transfer did not own the engine")
			}
			release()
			if e.commitIdleSample(epoch) {
				t.Fatal("a completed transfer did not invalidate the earlier idle observation")
			}
			if !e.CommitIdleShutdown() {
				t.Fatal("a released transfer still pinned the engine")
			}
			if _, err := hold(); !errors.Is(err, ErrEngineStopping) {
				t.Fatalf("transfer entered after committed idle exit: %v", err)
			}
		})
	}
}

func TestIdleSampleCannotOvertakeDataRestore(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	e.cfg.Swarm.Graph = false
	if err := e.cfg.Save(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "full.zwai-backup")
	if _, err := e.BackupData(t.Context(), backup.Options{Kind: backup.KindFull, Output: path}); err != nil {
		t.Fatal(err)
	}
	epoch := e.admissionEpoch
	if _, err := e.RestoreBackup(t.Context(), backup.RestoreOptions{Path: path, Confirm: true, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if generation, err := e.DataGeneration(); err != nil || generation != 1 {
		t.Fatalf("restore did not replace data: generation %d, %v", generation, err)
	}
	if e.commitIdleSample(epoch) {
		t.Fatal("idle exit committed on a sample taken before the data restore")
	}
}

func TestInitialRestoreInvalidatesAnIdleSample(t *testing.T) {
	e := newTestEngine(t)
	epoch := e.admissionEpoch
	e.BeginRestore()
	if e.CommitIdleShutdown() || e.ActiveWork() != 1 {
		t.Fatal("startup recovery did not keep the engine alive")
	}
	if e.admissionEpoch == epoch {
		t.Fatal("an idle observation preceded this startup restore")
	}
}

func TestIdleWinnerDoesNotConsumeTheNextScheduledFire(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("Idle scheduled check", "", "")
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := e.CreateSchedule(ScheduleInput{Kind: store.ScheduleThread, ThreadID: thread.ID,
		Title: "Next check", Prompt: "Inspect the saved result", EveryS: 60, CreatedBy: store.ScheduleCreatedHuman})
	if err != nil || schedule.TitleAuto {
		t.Fatalf("create explicitly titled schedule: %+v, %v", schedule, err)
	}
	if !e.CommitIdleShutdown() {
		t.Fatal("a future wake does not pin its engine")
	}
	if turn, err := e.RunScheduleNow(schedule.ID); turn != nil || !errors.Is(err, ErrEngineStopping) {
		t.Fatalf("a stopped engine consumed a scheduled fire: %+v, %v", turn, err)
	}
	if runs, err := e.store.ListRuns(schedule.ID); err != nil || len(runs) != 0 {
		t.Fatalf("refused scheduled fire left a run receipt: %+v, %v", runs, err)
	}
}
