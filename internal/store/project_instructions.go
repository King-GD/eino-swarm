package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

// A proposal is separate from SystemPrompt. Only the editor reads its body.
type InstructionProposal struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	TurnID    string    `json:"turn_id"`
	CreatedAt time.Time `json:"created_at"`
}

// A version is archived when it stops being current. Revision zero is the
// instruction in effect when a project was created or upgraded.
type InstructionVersion struct {
	ProjectID  string    `gorm:"primaryKey" json:"-"`
	Revision   int64     `gorm:"primaryKey;autoIncrement:false" json:"revision"`
	Text       string    `json:"text"`
	ArchivedAt time.Time `json:"archived_at"`
	ReplacedBy string    `json:"replaced_by"`
}

type InstructionDecision struct {
	Action     string `json:"action"`
	Revision   *int64 `json:"revision"`
	ProposalID string `json:"proposal_id,omitempty"`
	Restore    *int64 `json:"restore,omitempty"`
}

// Refuse bare SQL replacements, including those issued by an older client.
// This guards the supported write protocol, not an OS user with DDL access.
func installInstructionGuard(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// Replace earlier guard definitions without opening a write window.
		if err := tx.Exec("DROP TRIGGER IF EXISTS project_instruction_guard").Error; err != nil {
			return err
		}
		return tx.Exec(instructionGuard).Error
	})
}

const instructionGuard = `CREATE TRIGGER project_instruction_guard
 BEFORE UPDATE OF system_prompt, instruction_revision ON projects
 WHEN NEW.system_prompt IS NOT OLD.system_prompt OR NEW.instruction_revision IS NOT OLD.instruction_revision
 BEGIN
 SELECT RAISE(ABORT, 'project instruction requires a versioned editor save')
 WHERE NEW.instruction_revision IS NOT OLD.instruction_revision + 1 OR NOT EXISTS (
 SELECT 1 FROM instruction_versions WHERE project_id=OLD.id AND revision=OLD.instruction_revision
 AND text=COALESCE(OLD.system_prompt,''));
 END`

// One pending proposal per project. Even a second call by its author cannot
// change a proposal while the user is reviewing it.
func (s *Store) ProposeProjectInstruction(ctx context.Context, p *Project, turnID, text string) error {
	if text == p.SystemPrompt {
		return ErrProjectDescriptionConflict
	}
	pending, _ := json.Marshal(InstructionProposal{ID: NewID("pi_"), Text: text, TurnID: turnID, CreatedAt: time.Now().UTC()})
	res := s.db.WithContext(ctx).Exec(`UPDATE projects SET instruction_proposal=?
 WHERE id=? AND instruction_revision=? AND COALESCE(system_prompt,'')=? AND instruction_proposal IS NULL AND EXISTS (
 SELECT 1 FROM turns JOIN threads ON threads.id = turns.thread_id
 WHERE turns.id = ? AND turns.status = ? AND turns.project_id = projects.id
 AND COALESCE(turns.goal_continue, false) = false AND COALESCE(turns.schedule_continue, false) = false
 AND COALESCE(turns.schedule_run_id, '') = '' AND turns.graph_replay = false AND turns.image_command = false AND turns.ocr_command = false
 AND threads.project_id = projects.id AND COALESCE(threads.plan_mode, false) = false
 )`, string(pending), p.ID, p.InstructionRevision, p.SystemPrompt, turnID, TurnRunning)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrProjectDescriptionConflict
	}
	return nil
}

func instructionVersion(tx *gorm.DB, id string, revision int64) (*InstructionVersion, error) {
	var v InstructionVersion
	err := tx.Where("project_id=? AND revision=?", id, revision).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &v, err
}

func (s *Store) ProjectInstructionVersion(id string, revision int64) (*InstructionVersion, error) {
	return instructionVersion(s.db, id, revision)
}

func (s *Store) DecideProjectInstruction(id string, d InstructionDecision) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var p Project
		if err := tx.First(&p, "id=?", id).Error; err != nil {
			return err
		}
		if d.Revision == nil || *d.Revision != p.InstructionRevision {
			return ErrProjectDescriptionConflict
		}
		var text string
		switch d.Action {
		case "approve", "reject":
			if d.Restore != nil || d.ProposalID == "" || p.InstructionProposal == nil || p.InstructionProposal.ID != d.ProposalID {
				return ErrProjectDescriptionConflict
			}
			if d.Action == "reject" {
				return tx.Model(&p).UpdateColumn("instruction_proposal", nil).Error
			}
			text = p.InstructionProposal.Text
		case "restore":
			if d.ProposalID != "" || d.Restore == nil || *d.Restore < 0 || *d.Restore >= p.InstructionRevision {
				return ErrProjectDescriptionConflict
			}
			v, err := instructionVersion(tx, id, *d.Restore)
			if err != nil {
				return err
			}
			text = v.Text
		default:
			return ErrProjectDescriptionConflict
		}
		return saveInstruction(tx, &p, map[string]any{"system_prompt": text}, d.Action)
	})
}

func saveInstruction(tx *gorm.DB, p *Project, fields map[string]any, action string) error {
	now := time.Now().UTC()
	if fields["system_prompt"] != p.SystemPrompt {
		if err := tx.Create(&InstructionVersion{ProjectID: p.ID, Revision: p.InstructionRevision, Text: p.SystemPrompt, ArchivedAt: now, ReplacedBy: action}).Error; err != nil {
			return err
		}
		fields["instruction_revision"] = p.InstructionRevision + 1
		fields["instruction_proposal"] = nil
	} else {
		delete(fields, "system_prompt")
	}
	fields["updated_at"] = now
	res := tx.Model(&Project{}).Where("id=? AND instruction_revision=?", p.ID, p.InstructionRevision).Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrProjectDescriptionConflict
	}
	return nil
}
