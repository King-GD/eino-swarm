package store

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestStandaloneResultLookupUsesTheEarliestEligibleRun(t *testing.T) {
	s := openTestStore(t)
	selected := "pj_selected"
	row := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone, ProjectID: selected})
	var errorID, runningID, findingsID string
	fixtures := []struct {
		status, kind, project string
		archived              bool
		id                    *string
	}{
		{ScheduleRunFindings, ScheduleStandalone, selected, true, nil},
		{ScheduleRunError, ScheduleThread, selected, false, nil},
		{ScheduleRunFindings, ScheduleStandalone, "pj_other", false, nil},
		{ScheduleRunQuiet, ScheduleStandalone, selected, false, nil},
		{ScheduleRunSkippedBusy, ScheduleStandalone, selected, false, nil},
		{ScheduleRunError, "", selected, false, &errorID},
		{ScheduleRunRunning, ScheduleStandalone, selected, false, &runningID},
		{ScheduleRunFindings, ScheduleStandalone, selected, false, &findingsID},
	}
	for i, fixture := range fixtures {
		thread := &Thread{Title: "Inspection results", ProjectID: fixture.project, Archived: fixture.archived}
		if err := s.CreateThread(thread); err != nil {
			t.Fatal(err)
		}
		run := &ScheduleRun{
			ScheduleID: row.ID, ThreadID: thread.ID, Kind: fixture.kind, Status: fixture.status,
			CreatedAt: time.Date(2026, 10, 6, 8, i, 0, 0, time.UTC),
		}
		if err := s.CreateRun(run); err != nil {
			t.Fatal(err)
		}
		if fixture.id != nil {
			*fixture.id = thread.ID
		}
	}
	for _, want := range []string{errorID, runningID, findingsID} {
		got, err := s.StandaloneFindingsThread(row.ID, selected)
		if err != nil || got == nil || got.ID != want {
			t.Fatalf("destination=%+v err=%v want=%s", got, err, want)
		}
		if err := s.DeleteThread(want); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.StandaloneFindingsThread(row.ID, selected); err != nil || got != nil {
		t.Fatalf("no result should survive: %+v, %v", got, err)
	}
}

func TestScheduleReadStateUsesOneQueryAndDoesNotPersistProjection(t *testing.T) {
	s := openTestStore(t)
	archived := &Thread{Title: "Archived wake target", Archived: true}
	if err := s.CreateThread(archived); err != nil {
		t.Fatal(err)
	}
	missing := mustSchedule(t, s, &Schedule{Kind: ScheduleThread, ThreadID: "th_missing"})
	wake := mustSchedule(t, s, &Schedule{Kind: ScheduleThread, ThreadID: archived.ID})
	result := mustThread(t, s)
	job := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone, TargetThreadID: "unused", Running: true})
	if err := s.CreateRun(&ScheduleRun{
		ScheduleID: job.ID, ThreadID: result.ID, Kind: ScheduleStandalone, Status: ScheduleRunRunning,
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetSchedule(job.ID)
	if err != nil || stored.TargetThreadID != "" || stored.Running {
		t.Fatalf("read-only fields persisted: %+v, %v", stored, err)
	}
	var queries int
	if err := s.DB().Callback().Query().Before("gorm:query").Register("test_schedule_read_state", func(tx *gorm.DB) {
		if !tx.DryRun {
			queries++
		}
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.SchedulesWithState()
	if err != nil || len(rows) != 3 || queries != 1 {
		t.Fatalf("list used %d queries: %+v, %v", queries, rows, err)
	}
	wantTargets := map[string]string{wake.ID: archived.ID, missing.ID: "", job.ID: result.ID}
	for _, row := range rows {
		want, ok := wantTargets[row.ID]
		if !ok || row.TargetThreadID != want || row.Running != (row.ID == job.ID) {
			t.Fatalf("wrong schedule read state: %+v", row)
		}
	}
	rows, err = s.SchedulesWithState(wake.ID)
	if err != nil || len(rows) != 1 || rows[0].TargetThreadID != archived.ID || queries != 2 {
		t.Fatalf("detail used %d cumulative queries: %+v, %v", queries, rows, err)
	}
}

func TestStandaloneCompletedResultsProtectOnlyFindingsAndErrors(t *testing.T) {
	s := openTestStore(t)
	row := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone})
	for _, status := range []string{ScheduleRunRunning, ScheduleRunQuiet, ScheduleRunError, ScheduleRunFindings} {
		thread := mustThread(t, s)
		if err := s.CreateRun(&ScheduleRun{
			ScheduleID: row.ID, ThreadID: thread.ID, Kind: ScheduleStandalone, Status: status,
		}); err != nil {
			t.Fatal(err)
		}
		keep, err := s.HasStandaloneCompletedResult(thread.ID, row.ID)
		if err != nil || keep != (status == ScheduleRunError || status == ScheduleRunFindings) {
			t.Fatalf("run status %s: keep=%t err=%v", status, keep, err)
		}
	}
}

func TestHumanDeletionOfDoneIndependentScheduleRespectsDestination(t *testing.T) {
	s := openTestStore(t)
	row := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone, Status: ScheduleDone})
	if got, err := s.CancelIndependentScheduleAtDestination(row.ID, ScheduleThread, "th_previous"); got != nil || err == nil {
		t.Fatalf("deletion accepted a stale destination: %+v, %v", got, err)
	}
	if got, err := s.CancelSchedule(row.ID); got != nil || err != nil {
		t.Fatalf("ordinary cancellation changed completed history: %+v, %v", got, err)
	}
	for _, changed := range []bool{true, false} {
		got, err := s.CancelIndependentScheduleAtDestination(row.ID, ScheduleStandalone, "")
		if err != nil || (got != nil) != changed || (got != nil && got.Status != ScheduleCancelled) {
			t.Fatalf("delete expected change=%t, got %+v, %v", changed, got, err)
		}
	}
}

func TestScheduleResumeComputesFromTheCurrentRowAndCommitsWithItsStatus(t *testing.T) {
	s := openTestStore(t)
	now := time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)
	row := mustSchedule(t, s, &Schedule{
		Kind: ScheduleStandalone, Status: SchedulePaused, EveryS: 60, NextRunAt: now.Add(-time.Hour),
	})
	if err := s.UpdateSchedule(row.ID, map[string]any{"every_s": 120}); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("private resume calculation fault")
	for _, fail := range []bool{true, false} {
		prior, err := s.PatchScheduleFieldsWithResume(row.ID, map[string]any{"status": ScheduleActive}, 2,
			func(current Schedule) (time.Time, error) {
				if current.EveryS != 120 || current.Status != SchedulePaused {
					t.Errorf("resume computed against stale row: %+v", current)
				}
				if fail {
					return time.Time{}, cause
				}
				return now.Add(time.Duration(current.EveryS) * time.Second), nil
			})
		stored, loadErr := s.GetSchedule(row.ID)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if fail {
			if prior != nil || !errors.Is(err, cause) || stored.Status != SchedulePaused || !stored.NextRunAt.Equal(row.NextRunAt) {
				t.Fatalf("failed resume left partial state: prior=%+v stored=%+v err=%v", prior, stored, err)
			}
		} else if err != nil || prior == nil || prior.Status != SchedulePaused || stored.Status != ScheduleActive || !stored.NextRunAt.Equal(now.Add(2*time.Minute)) {
			t.Fatalf("resume missed status or next slot: prior=%+v stored=%+v err=%v", prior, stored, err)
		}
	}
}

func TestMovingAConversationMovesWakeAttributionBeforeDeletingTheOldProject(t *testing.T) {
	s := openTestStore(t)
	oldProject, newProject := &Project{Name: "Old workspace"}, &Project{Name: "New workspace"}
	for _, p := range []*Project{oldProject, newProject} {
		if err := s.CreateProject(p); err != nil {
			t.Fatal(err)
		}
	}
	thread := &Thread{Title: "Inspection", ProjectID: oldProject.ID}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	wake := mustSchedule(t, s, &Schedule{Kind: ScheduleThread, ThreadID: thread.ID, ProjectID: oldProject.ID})
	job := mustSchedule(t, s, &Schedule{
		Kind: ScheduleStandalone, OriginThreadID: thread.ID, ProjectID: oldProject.ID,
	})
	if err := s.SetThreadProject(thread.ID, newProject.ID); err != nil {
		t.Fatal(err)
	}
	moved, err := s.GetSchedule(wake.ID)
	if err != nil || moved.ProjectID != newProject.ID || moved.ThreadID != thread.ID {
		t.Fatalf("project move left stale wake attribution: %+v, %v", moved, err)
	}
	if err := s.DeleteProject(oldProject.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetSchedule(wake.ID); err != nil || got.Status != ScheduleActive {
		t.Fatalf("old project's deletion cancelled a moved wake: %+v, %v", got, err)
	}
	if got, err := s.GetSchedule(job.ID); err != nil || got.Status != ScheduleCancelled {
		t.Fatalf("old project's deletion did not cancel its standalone job: %+v, %v", got, err)
	}
}

func TestManagerWakeWritesUseCurrentProjectMembership(t *testing.T) {
	s := openTestStore(t)
	thread := &Thread{Title: "Inspection", ProjectID: "pj_latest"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	row := &Schedule{
		Kind: ScheduleThread, ThreadID: thread.ID, ProjectID: "pj_previous", CreatedBy: ScheduleCreatedManager,
	}
	if err := s.CreateScheduleForTurn(nil, row, 2); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"pj_latest", ""} {
		got, err := s.GetSchedule(row.ID)
		if err != nil || got.ProjectID != expected {
			t.Fatalf("wake stored stale project membership: %+v, %v", got, err)
		}
		if expected == "" {
			break
		}
		if err := s.SetThreadProject(thread.ID, ""); err != nil {
			t.Fatal(err)
		}
		if err := s.ReplaceThreadWakeForTurn(nil, thread.ID, row.ID, map[string]any{"project_id": "pj_previous"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScheduleRetargetReadsProjectMembershipAtCommit(t *testing.T) {
	s := openTestStore(t)
	thread := &Thread{Title: "Retarget destination", ProjectID: "pj_before"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	row := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone})
	fields := map[string]any{"kind": ScheduleThread, "thread_id": thread.ID, "project_id": thread.ProjectID}
	if err := s.SetThreadProject(thread.ID, "pj_after"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PatchScheduleFields(row.ID, fields, 1); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSchedule(row.ID)
	if err != nil || got.ProjectID != "pj_after" || got.ThreadID != thread.ID {
		t.Fatalf("retarget kept the earlier project snapshot: %+v, %v", got, err)
	}
}

func TestScheduleRetargetRefusesUnavailableThreadAtCommit(t *testing.T) {
	for _, unavailable := range []string{"archived", "deleted", "storage failure"} {
		t.Run(unavailable, func(t *testing.T) {
			s := openTestStore(t)
			thread := mustThread(t, s)
			row := mustSchedule(t, s, &Schedule{Kind: ScheduleStandalone})
			run := &ScheduleRun{ScheduleID: row.ID, Status: ScheduleRunFindings}
			if err := s.CreateRun(run); err != nil {
				t.Fatal(err)
			}
			var err error
			switch unavailable {
			case "archived":
				err = s.UpdateThread(thread.ID, map[string]any{"archived": true})
			case "deleted":
				err = s.DeleteThread(thread.ID)
			case "storage failure":
				err = s.DB().Migrator().DropTable(&Thread{})
			}
			if err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{"kind": ScheduleThread, "thread_id": thread.ID, "project_id": ""}
			if got, err := s.PatchScheduleFields(row.ID, fields, 1); err == nil || got != nil {
				t.Fatalf("unavailable destination accepted: %+v, %v", got, err)
			}
			got, err := s.GetSchedule(row.ID)
			historical, runErr := s.GetRun(run.ID)
			if err != nil || got.Kind != ScheduleStandalone || runErr != nil || historical.Kind != "" {
				t.Fatalf("failed retarget left partial state: schedule=%+v run=%+v err=%v runErr=%v", got, historical, err, runErr)
			}
		})
	}
}
