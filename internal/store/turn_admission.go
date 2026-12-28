package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrFollowupChanged tells the sender to reload the queue before retrying.
var ErrFollowupChanged = fmt.Errorf("waiting request changed: %w", ErrNotFound)

// ErrFollowupPlanning keeps the row and its attachments available for planning.
var ErrFollowupPlanning = errors.New("this request can only be delivered in planning mode. Return to planning or submit a new request")

// ErrPlanChanged refuses a turn whose prepared tools refer to an old plan state.
var ErrPlanChanged = errors.New("the plan changed while this turn was being prepared")

// FirstFollowup reads the next waiting request without consuming it.
func (s *Store) FirstFollowup(threadID string) (*Followup, error) {
	var items []Followup
	err := s.db.Where("thread_id = ?", threadID).Order("seq asc").Limit(1).Find(&items).Error
	if err != nil {
		return nil, fmt.Errorf("store: get next follow-up: %w", err)
	}
	if len(items) == 0 {
		return nil, nil
	}
	return &items[0], nil
}

func deleteFollowupRevision(tx *gorm.DB, queued *Followup, oldest bool) error {
	match := tx.Where("id = ? AND thread_id = ? AND seq = ?", queued.ID, queued.ThreadID, queued.Seq)
	if oldest {
		first := tx.Session(&gorm.Session{NewDB: true}).Model(&Followup{}).
			Select("id").Where("thread_id = ?", queued.ThreadID).Order("seq asc").Limit(1)
		match = match.Where("id = (?)", first)
	}
	// Both steering and starting a turn claim inside a transaction. Check
	// the actual deleted row even if the caller had a different snapshot.
	var claimed Followup
	result := match.Clauses(clause.Returning{Columns: []clause.Column{{Name: "execution_allowed"}}}).Delete(&claimed)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrFollowupChanged
	}
	if !claimed.ExecutionAllowed {
		var th Thread
		if err := tx.Select("plan_mode").First(&th, "id = ?", queued.ThreadID).Error; err != nil {
			return err
		}
		if !th.PlanMode {
			return ErrFollowupPlanning
		}
	}
	return nil
}

type TurnAdmission struct {
	Turn          *Turn
	Input         Message
	Attachments   []Attachment
	Followup      *Followup
	FirstFollowup bool
	InheritedFrom string
	Plan          *PlanTurnAdmission
	Goal          *GoalTurnAdmission
	OneShotFire   *OneShotFireAdmission
	NewOCRThread  *Thread
	InitialEvent  *Event
}

type PlanTurnAdmission struct {
	ExpectedMode   bool
	Implementation *PlanImplementation
}

type PlanImplementation struct {
	ExpectedMarkdown string
	Markdown         string
}

func implementationDigest(markdown string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(markdown)))
}

// MatchesImplementation requires an actual stored binding. Older turns
// cannot identify the original body from a later thread snapshot.
func (t *Turn) MatchesImplementation(markdown string) bool {
	return t.ImplementationDigest != "" && t.ImplementationDigest == implementationDigest(markdown)
}

func admitPlanTurn(tx *gorm.DB, threadID string, plan *PlanTurnAdmission) error {
	var current Thread
	if err := tx.Select("plan_mode", "plan_markdown").First(&current, "id = ?", threadID).Error; err != nil {
		return err
	}
	if current.PlanMode != plan.ExpectedMode {
		return ErrPlanChanged
	}
	if implement := plan.Implementation; implement != nil {
		if !current.PlanMode || current.PlanMarkdown != implement.ExpectedMarkdown {
			return ErrPlanChanged
		}
		result := tx.Model(&Thread{}).Where("id = ?", threadID).
			Updates(map[string]any{"plan_mode": false, "plan_markdown": implement.Markdown})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("admitted plan implementation wrote %d rows", result.RowsAffected)
		}
	}
	return nil
}

// CreateAdmittedTurn commits a recoverable turn, its input and any admission
// evidence. If it consumes a waiting request, its revision is part of the write.
func (s *Store) CreateAdmittedTurn(ctx context.Context, admission TurnAdmission) ([]Event, error) {
	turn, input := admission.Turn, admission.Input
	if admission.Followup != nil && admission.Followup.ThreadID != turn.ThreadID {
		return nil, ErrNotFound
	}
	if th := admission.NewOCRThread; th != nil && (th.ID == "" || th.ID != turn.ThreadID || th.ProjectID != turn.ProjectID || !turn.OCRCommand || admission.OneShotFire != nil || admission.InitialEvent == nil) {
		return nil, ErrNotFound
	}
	s.initTurn(turn)
	threadID := turn.ThreadID
	input.ThreadID, input.TurnID, input.CreatedAt = threadID, turn.ID, turn.StartedAt
	input.Seq = s.nextSeq(s.msgSeq, threadID, func() int64 { return s.maxSeq(&Message{}, "seq", threadID) })
	var resume, initial, inheritance *Event
	if admission.Goal != nil && admission.Goal.ResumeEvent != nil {
		seq, err := s.nextEventSeq(threadID)
		if err != nil {
			return nil, err
		}
		event := *admission.Goal.ResumeEvent
		event.ThreadID, event.Seq, event.CreatedAt = threadID, seq, turn.StartedAt
		resume = &event
	}
	if admission.InitialEvent != nil {
		seq, err := s.nextEventSeq(threadID)
		if err != nil {
			return nil, err
		}
		event := *admission.InitialEvent
		event.ThreadID, event.TurnID, event.Seq, event.CreatedAt = threadID, turn.ID, seq, turn.StartedAt
		initial = &event
	}
	if admission.InheritedFrom != "" {
		seq, err := s.nextEventSeq(threadID)
		if err != nil {
			return nil, err
		}
		inheritance = newHistoryRegistryInheritance(threadID, turn.ID, admission.InheritedFrom, seq)
	}
	var events []Event
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if th := admission.NewOCRThread; th != nil {
			if err := insertThreadRow(tx, th); err != nil {
				return err
			}
		}
		if fire := admission.OneShotFire; fire != nil && fire.NewThread != nil {
			if err := insertOneShotThread(tx, turn, fire); err != nil {
				return err
			}
		}
		turn.ImplementationDigest = ""
		if admission.Plan != nil {
			if err := admitPlanTurn(tx, threadID, admission.Plan); err != nil {
				return err
			}
			if impl := admission.Plan.Implementation; impl != nil && initial != nil && initial.Kind == KindPlanImplemented {
				turn.ImplementationDigest = implementationDigest(impl.Markdown)
			}
		}
		if admission.Followup != nil {
			if err := deleteFollowupRevision(tx, admission.Followup, admission.FirstFollowup); err != nil {
				return err
			}
		}
		if admission.Goal != nil {
			if err := admitGoalTurn(tx, threadID, admission.Goal, resume); err != nil {
				return err
			}
			if resume != nil {
				events = append(events, *resume)
			}
		}
		if written := tx.Create(turn); written.Error != nil {
			return written.Error
		} else if written.RowsAffected != 1 {
			return fmt.Errorf("admitted turn wrote %d rows", written.RowsAffected)
		}
		if admission.OneShotFire != nil {
			if err := admitOneShotFire(tx, turn, admission.OneShotFire); err != nil {
				return err
			}
		} else if turn.ScheduleContinue && turn.ScheduleRunID != "" {
			if err := bindScheduleRun(tx, turn); err != nil {
				return err
			}
		}
		for _, file := range admission.Attachments {
			if err := bindAttachmentTurn(tx, threadID, file.RelPath, turn.ID); err != nil {
				return err
			}
		}
		if written := tx.Create(&input); written.Error != nil {
			return written.Error
		} else if written.RowsAffected != 1 {
			return fmt.Errorf("admitted turn input wrote %d rows", written.RowsAffected)
		}
		if initial != nil {
			if err := insertTimelineEvent(tx, initial); err != nil {
				return err
			}
			events = append(events, *initial)
		}
		if inheritance != nil {
			created, err := writeHistoryRegistryInheritance(tx, inheritance)
			if err != nil {
				return err
			}
			if !created {
				return ErrHistoryRegistryInheritanceInvalid
			}
			events = append(events, *inheritance)
		}
		if initial != nil {
			return verifyHistoryReceipt(tx, initial)
		}
		return nil
	})
	if err := s.threadWriteErr(threadID, err); err != nil {
		if fire := admission.OneShotFire; admission.NewOCRThread != nil || fire != nil && fire.NewThread != nil {
			s.forgetThreadSeqs(threadID)
		}
		return nil, fmt.Errorf("store: admit turn: %w", err)
	}
	return events, nil
}
