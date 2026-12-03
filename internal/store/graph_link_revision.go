package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func (w *graphWriter) linkResult(row GraphLink, created bool) graph.LinkResult {
	result := graph.LinkResult{ID: row.ID, From: row.FromID, To: row.ToID, Rel: row.Rel, Created: created}
	if w.strictEvidence {
		result.Status, result.Version = row.Status, row.Version
	}
	return result
}

func (w *graphWriter) reviseLink(in graph.LinkInput) (graph.LinkResult, error) {
	if in.Version <= 0 {
		return graph.LinkResult{}, fmt.Errorf("%w: revise a link by id and current version; its endpoints and relation stay fixed", graph.ErrInvalid)
	}
	var row GraphLink
	if err := w.tx.Take(&row, "id = ? AND owner_id = ?", in.ID, w.owner()).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return graph.LinkResult{}, fmt.Errorf("%w: this link does not exist in the task", graph.ErrInvalid)
		}
		return graph.LinkResult{}, err
	}
	if row.Version != in.Version {
		return graph.LinkResult{}, fmt.Errorf("%w: link is at version %d, not %d; read it again", graph.ErrConflict, row.Version, in.Version)
	}
	if in.From != "" || in.To != "" || in.Rel != "" {
		if in.From != row.FromID || in.To != row.ToID || in.Rel != row.Rel {
			return graph.LinkResult{}, fmt.Errorf("%w: the supplied endpoints and relation must match the existing link", graph.ErrInvalid)
		}
	}
	status := in.Status
	if status == "" {
		status = row.Status
	}
	if status != graph.LinkCurrent && status != graph.LinkSuperseded {
		return graph.LinkResult{}, fmt.Errorf("%w: link status must be current or superseded", graph.ErrInvalid)
	}
	patch, err := graph.CleanLinkAttrs(in.Attrs)
	if err != nil {
		return graph.LinkResult{}, err
	}
	if status == graph.LinkCurrent {
		if err := w.requireDirectoryLinkObservation(row, in.Citations); err != nil {
			return graph.LinkResult{}, err
		}
	}
	attrs := map[string]any{}
	maps.Copy(attrs, row.Attrs)
	maps.Copy(attrs, patch)
	if _, err := graph.CleanLinkAttrs(attrs); err != nil {
		return graph.LinkResult{}, err
	}
	changed := status != row.Status || !sameAttrs(attrs, row.Attrs)
	evidence := unionEvidence(row.Evidence, w.evidence)
	if !changed && sameGraphEvidence(evidence, row.Evidence) {
		return w.linkResult(row, false), nil
	}
	update := map[string]any{"evidence": evidenceJSON(evidence)}
	if changed {
		if err := w.requireNewerEvidence(row.Evidence); err != nil {
			return graph.LinkResult{}, err
		}
		if row.HumanRecorded && !w.hasNewerEvidence(row.HumanThroughSeq) {
			return graph.LinkResult{}, fmt.Errorf("%w: this relationship was corrected after the cited evidence", graph.ErrConflict)
		}
		if status == graph.LinkSuperseded {
			detail, _ := patch["detail"].(string)
			if detail == "" {
				return graph.LinkResult{}, fmt.Errorf("%w: a superseded link needs the reason in attrs.detail", graph.ErrInvalid)
			}
		}
		prior := snapshotGraphLink(row)
		history, err := json.Marshal(append(row.History, prior))
		if err != nil {
			return graph.LinkResult{}, err
		}
		row.Version++
		row.Status = status
		update["version"], update["status"], update["attrs"], update["history"] = row.Version, status, attrsJSON(attrs), string(history)
		update["evidence"] = evidenceJSON(unionEvidence(nil, w.evidence))
		update["human_recorded"] = false
	} else if row.HumanRecorded && !w.hasNewerEvidence(row.HumanThroughSeq) {
		return w.linkResult(row, false), nil
	}
	saved := w.tx.Model(&GraphLink{}).Where("id = ? AND owner_id = ? AND version = ?", row.ID, w.owner(), in.Version).UpdateColumns(update)
	if saved.Error != nil {
		return graph.LinkResult{}, saved.Error
	}
	if saved.RowsAffected != 1 {
		return graph.LinkResult{}, fmt.Errorf("%w: link changed during revision", graph.ErrConflict)
	}
	return w.linkResult(row, false), nil
}

func snapshotGraphLink(row GraphLink) GraphLinkVersion {
	return GraphLinkVersion{Version: row.Version, Status: row.Status, Attrs: row.Attrs, Evidence: row.Evidence, HumanRecorded: row.HumanRecorded}
}
