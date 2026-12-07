package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

const graphCorrectionReceiptPrefix = "graph-human-correction:"

type graphCorrectionChange struct {
	ID     string `json:"id"`
	Before int64  `json:"before,omitempty"`
	After  string `json:"after_sha256"`
}

type graphCorrectionSubject struct {
	ID     string `json:"id"`
	Digest string `json:"sha256"`
}

type graphCorrectionReceipt struct {
	Result       graph.CorrectionResult   `json:"result"`
	Action       string                   `json:"action"`
	Reason       string                   `json:"reason,omitempty"`
	UndoRevision int64                    `json:"undo_revision,omitempty"`
	Links        []graphCorrectionChange  `json:"links"`
	NewSubjects  []graphCorrectionSubject `json:"new_subjects,omitempty"`
}

// ApplyGraphCorrection applies a confirmed human decision to one task graph.
// It does not create a chat turn or use a model's graph caller authority.
func (s *Store) ApplyGraphCorrection(ctx context.Context, threadID string, in graph.Correction) (graph.CorrectionResult, error) {
	if err := in.Valid(); err != nil {
		return graph.CorrectionResult{}, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return graph.CorrectionResult{}, fmt.Errorf("%w: invalid correction body: %v", graph.ErrInvalid, err)
	}
	key := graphCorrectionReceiptPrefix + graphTextSHA(fmt.Sprintf("%q/%q", threadID, in.RequestID))
	digest := graphTextSHA(string(raw))
	var result graph.CorrectionResult
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = applyGraphCorrection(tx, threadID, key, digest, in)
		return err
	})
	if err != nil {
		return graph.CorrectionResult{}, fmt.Errorf("store: correct task graph: %w", err)
	}
	return result, nil
}

func applyGraphCorrection(tx *gorm.DB, threadID, key, digest string, in graph.Correction) (graph.CorrectionResult, error) {
	var result graph.CorrectionResult
	var thread Thread
	if err := tx.Select("id").Take(&thread, "id = ?", threadID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return result, ErrNotFound
		}
		return result, err
	}
	var previous GraphRevision
	err := tx.Where("owner_id = ? AND request_key = ?", threadID, key).Take(&previous).Error
	if err == nil {
		if previous.RequestHash != digest {
			return result, fmt.Errorf("%w: this correction request_id was already used for another change", graph.ErrConflict)
		}
		var saved graphCorrectionReceipt
		if err := json.Unmarshal([]byte(previous.Payload), &saved); err != nil {
			return result, err
		}
		saved.Result.Replayed = true
		return saved.Result, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, err
	}
	evidence, err := graphCorrectionEvidence(tx, threadID, in.Source)
	if err != nil {
		return result, err
	}
	var through int64
	if err := tx.Model(&Event{}).Where("thread_id = ?", threadID).Select("COALESCE(MAX(seq),0)").Scan(&through).Error; err != nil {
		return result, err
	}
	last, err := graphRevision(tx, threadID)
	if err != nil {
		return result, err
	}
	curation, err := curateGraph(tx, threadID)
	if err != nil {
		return result, err
	}
	w := &graphCorrectionWriter{graphWriter: graphWriter{tx: tx, cat: graph.MustDefault(), ownerID: threadID,
		caller: GraphCaller{ThreadID: threadID}, now: time.Now().UTC(), evidence: evidence}, curation: curation, through: through}
	receipt := graphCorrectionReceipt{Action: in.Action, Reason: strings.TrimSpace(in.Reason), UndoRevision: in.UndoRevision}
	affected, err := w.correct(in, &receipt)
	if err != nil {
		return result, err
	}
	if err = w.recordCreatedSubjects(&receipt); err != nil {
		return result, err
	}
	receipt.Result = graph.CorrectionResult{Revision: last + 1, LinkID: affected.ID, LinkVersion: affected.Version}
	body, err := json.Marshal(receipt)
	if err != nil {
		return result, err
	}
	revision := GraphRevision{OwnerID: threadID, ThreadID: threadID, Revision: last + 1, CreatedAt: w.now,
		RequestKey: &key, RequestHash: digest, Payload: string(body)}
	if err := tx.Create(&revision).Error; err != nil {
		return result, err
	}
	return receipt.Result, nil
}

type graphCorrectionWriter struct {
	graphWriter
	curation graphCuration
	through  int64
}

func (w *graphCorrectionWriter) correct(in graph.Correction, receipt *graphCorrectionReceipt) (GraphLink, error) {
	if in.Action == graph.CorrectionUndo {
		return w.undo(in.UndoRevision, receipt)
	}
	var target GraphLink
	if in.Action != graph.CorrectionAdd {
		var err error
		target, err = w.correctionLink(in.LinkID)
		if err != nil {
			return GraphLink{}, err
		}
		if target.Version != in.LinkVersion || target.Status != graph.LinkCurrent {
			return GraphLink{}, fmt.Errorf("%w: the relationship has changed; review its current version", graph.ErrConflict)
		}
		first, second := w.curation.canonicalID(target.FromID), w.curation.canonicalID(target.ToID)
		if w.curation.excluded[first] || w.curation.excluded[second] {
			return GraphLink{}, fmt.Errorf("%w: the relationship no longer has visible endpoints", graph.ErrConflict)
		}
		if err := w.checkOtherCurrentLinks(first, second, target.Rel, target.ID); err != nil {
			return GraphLink{}, err
		}
	}
	switch in.Action {
	case graph.CorrectionAdd:
		return w.addCorrectionLink(in, receipt)
	case graph.CorrectionEdit:
		return w.saveCorrectionLink(target, correctionDetail(target.Attrs, in.Detail), target.Status, w.evidence, receipt)
	case graph.CorrectionReplace:
		added, err := w.addCorrectionLink(in, receipt)
		if err != nil {
			return GraphLink{}, err
		}
		if _, err := w.saveCorrectionLink(target, withdrawalDetail(target.Attrs, in.Reason), graph.LinkSuperseded, w.evidence, receipt); err != nil {
			return GraphLink{}, err
		}
		return added, nil
	default: // withdraw
		return w.saveCorrectionLink(target, withdrawalDetail(target.Attrs, in.Reason), graph.LinkSuperseded, w.evidence, receipt)
	}
}

func correctionDetail(previous map[string]any, detail string) map[string]any {
	attrs := make(map[string]any, len(previous)+1)
	maps.Copy(attrs, previous)
	if detail = strings.TrimSpace(detail); detail == "" {
		delete(attrs, "detail")
	} else {
		attrs["detail"] = detail
	}
	return attrs
}

func withdrawalDetail(previous map[string]any, reason string) map[string]any {
	if strings.TrimSpace(reason) == "" {
		return previous
	}
	return correctionDetail(previous, reason)
}

func (w *graphCorrectionWriter) correctionLink(id string) (GraphLink, error) {
	var link GraphLink
	err := w.tx.Where("owner_id = ? AND id = ?", w.owner(), id).Take(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GraphLink{}, fmt.Errorf("%w: the relationship does not exist in this task", graph.ErrInvalid)
	}
	return link, err
}

func (w *graphCorrectionWriter) checkOtherCurrentLinks(from, to, rel, except string) error {
	var count int64
	err := w.tx.Model(&GraphLink{}).Where("owner_id = ? AND from_id IN ? AND to_id IN ? AND rel = ? AND status = ? AND id <> ?",
		w.owner(), w.curation.withAliases([]string{from}), w.curation.withAliases([]string{to}), rel, graph.LinkCurrent, except).Count(&count).Error
	if err == nil && count != 0 {
		err = fmt.Errorf("%w: this relationship already has another stored assertion", graph.ErrConflict)
	}
	return err
}

func (w *graphCorrectionWriter) addCorrectionLink(in graph.Correction, receipt *graphCorrectionReceipt) (GraphLink, error) {
	from, err := w.correctionEndpoint(in.From)
	if err != nil {
		return GraphLink{}, err
	}
	to, err := w.correctionEndpoint(in.To)
	if err != nil {
		return GraphLink{}, err
	}
	rel := strings.TrimSpace(in.Rel)
	if from == to || utf8.RuneCountInString(rel) > graph.MaxRel || !utf8.ValidString(rel) {
		return GraphLink{}, fmt.Errorf("%w: a relationship needs distinct endpoints and a valid relation", graph.ErrInvalid)
	}
	if err := w.checkOtherCurrentLinks(from, to, rel, ""); err != nil {
		return GraphLink{}, err
	}
	attrs, err := graph.CleanLinkAttrs(correctionDetail(nil, in.Detail))
	if err != nil {
		return GraphLink{}, err
	}
	var previous GraphLink
	err = w.tx.Where("owner_id = ? AND from_id = ? AND to_id = ? AND rel = ?", w.owner(), from, to, rel).Take(&previous).Error
	if err == nil {
		return w.saveCorrectionLink(previous, attrs, graph.LinkCurrent, w.evidence, receipt)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return GraphLink{}, err
	}
	row := GraphLink{ID: NewID("lk_"), OwnerID: w.owner(), ThreadID: w.owner(), FromID: from, ToID: to, Rel: rel,
		Attrs: attrs, Evidence: w.evidence, Status: graph.LinkCurrent, Version: 1, CreatedAt: w.now,
		HumanRecorded: true, HumanThroughSeq: w.through}
	if err := w.tx.Create(&row).Error; err != nil {
		return GraphLink{}, err
	}
	return row, recordCorrectionLink(receipt, row, 0)
}

func (w *graphCorrectionWriter) correctionEndpoint(input *graph.CorrectionEndpoint) (string, error) {
	id := input.ID
	if id == "" {
		subject := graph.ClassifyRepositorySubject(graph.SubjectInput{Kind: input.Kind, Attrs: input.Attrs})
		kind := w.cat.Kind(subject.Kind)
		if kind == nil {
			return "", fmt.Errorf("%w: unknown endpoint kind %q", graph.ErrInvalid, input.Kind)
		}
		attrs, err := kind.Clean(subject.Attrs)
		if err != nil {
			return "", err
		}
		if kind.ID == "other" && graph.ExplanationName(kind.DisplayName(attrs)) {
			return "", fmt.Errorf("%w: an endpoint needs a name, not an explanation", graph.ErrInvalid)
		}
		keys, err := kind.IdentityKeys(attrs)
		if err != nil {
			return "", err
		}
		matches, err := w.matchKeys(kind.ID, keys)
		if err != nil {
			return "", err
		}
		switch len(matches) {
		case 0:
			created, err := w.createSubject(graph.SubjectInput{}, kind, attrs, keys)
			return created.ID, err
		case 1:
			id = matches[0]
		default:
			return "", &graph.AmbiguousError{IDs: matches}
		}
	}
	id = w.curation.canonicalID(id)
	if w.curation.excluded[id] {
		// A successful correction needs a visible result. A node hidden
		// solely because its human-created relationship was undone becomes
		// visible again when the user gives it another current relationship.
		var subject GraphSubject
		if err := w.tx.Select("kind", "name", "hidden_by_correction_undo").
			Where("owner_id = ? AND id = ?", w.owner(), id).Take(&subject).Error; err != nil {
			return "", err
		}
		if !subject.HiddenByCorrectionUndo || (subject.Kind == "other" && graph.ExplanationName(subject.Name)) {
			return "", fmt.Errorf("%w: the endpoint is no longer visible; choose another subject", graph.ErrConflict)
		}
	}
	return w.resolveSubject(id)
}

func (w *graphCorrectionWriter) saveCorrectionLink(row GraphLink, attrs map[string]any, status string, evidence []graph.Evidence,
	receipt *graphCorrectionReceipt) (GraphLink, error) {
	attrs, err := graph.CleanLinkAttrs(attrs)
	if err != nil {
		return GraphLink{}, err
	}
	before := row.Version
	row.History = append(row.History, snapshotGraphLink(row))
	history, err := json.Marshal(row.History)
	if err != nil {
		return GraphLink{}, err
	}
	row.Version++
	row.Attrs, row.Evidence, row.Status = attrs, evidence, status
	row.HumanRecorded, row.HumanThroughSeq = true, max(row.HumanThroughSeq, w.through)
	update := w.tx.Model(&GraphLink{}).Where("owner_id = ? AND id = ? AND version = ?", w.owner(), row.ID, before).
		UpdateColumns(map[string]any{"version": row.Version, "status": status, "attrs": attrsJSON(attrs),
			"evidence": evidenceJSON(evidence), "history": string(history), "human_recorded": true, "human_through_seq": row.HumanThroughSeq})
	if update.Error != nil {
		return GraphLink{}, update.Error
	}
	if update.RowsAffected != 1 {
		return GraphLink{}, graph.ErrConflict
	}
	return row, recordCorrectionLink(receipt, row, before)
}

func recordCorrectionLink(receipt *graphCorrectionReceipt, link GraphLink, before int64) error {
	digest, err := graphCorrectionLinkDigest(link)
	if err == nil {
		receipt.Links = append(receipt.Links, graphCorrectionChange{ID: link.ID, Before: before, After: digest})
	}
	return err
}

func graphCorrectionLinkDigest(link GraphLink) (string, error) {
	snapshot := snapshotGraphLink(link)
	if len(snapshot.Evidence) == 0 {
		snapshot.Evidence = nil
	}
	return graphCorrectionDigest(snapshot)
}

func graphCorrectionDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return graphTextSHA(string(raw)), nil
}

func (w *graphCorrectionWriter) undo(revision int64, receipt *graphCorrectionReceipt) (GraphLink, error) {
	var row GraphRevision
	err := w.tx.Where("owner_id = ? AND revision = ? AND request_key LIKE ?", w.owner(), revision, graphCorrectionReceiptPrefix+"%").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GraphLink{}, fmt.Errorf("%w: the correction does not exist in this task", graph.ErrInvalid)
	}
	if err != nil {
		return GraphLink{}, err
	}
	var previous graphCorrectionReceipt
	if err := json.Unmarshal([]byte(row.Payload), &previous); err != nil {
		return GraphLink{}, err
	}
	if previous.Action == graph.CorrectionUndo || len(previous.Links) == 0 {
		return GraphLink{}, fmt.Errorf("%w: choose an original human correction to undo", graph.ErrInvalid)
	}
	var affected GraphLink
	for _, change := range previous.Links {
		link, err := w.correctionLink(change.ID)
		if err != nil {
			return GraphLink{}, err
		}
		digest, err := graphCorrectionLinkDigest(link)
		if err != nil {
			return GraphLink{}, err
		}
		if digest != change.After {
			return GraphLink{}, fmt.Errorf("%w: the relationship changed after this correction", graph.ErrConflict)
		}
		prior := GraphLinkVersion{Status: graph.LinkSuperseded, Attrs: link.Attrs, Evidence: link.Evidence}
		if change.Before != 0 {
			i := slices.IndexFunc(link.History, func(prior GraphLinkVersion) bool { return prior.Version == change.Before })
			if i < 0 {
				return GraphLink{}, fmt.Errorf("%w: the previous relationship version is unavailable", graph.ErrConflict)
			}
			prior = link.History[i]
		}
		if prior.Status == graph.LinkCurrent {
			if err := w.checkOtherCurrentLinks(w.curation.canonicalID(link.FromID), w.curation.canonicalID(link.ToID), link.Rel, link.ID); err != nil {
				return GraphLink{}, err
			}
		}
		saved, err := w.saveCorrectionLink(link, prior.Attrs, prior.Status, prior.Evidence, receipt)
		if err != nil {
			return GraphLink{}, err
		}
		if saved.Status == graph.LinkCurrent || affected.ID == "" {
			affected = saved
		}
	}
	if err := w.hideUndoneSubjects(previous.NewSubjects); err != nil {
		return GraphLink{}, err
	}
	return affected, nil
}

func (w *graphCorrectionWriter) recordCreatedSubjects(receipt *graphCorrectionReceipt) error {
	for _, id := range w.createdSubjects {
		var row GraphSubject
		if err := w.tx.Where("owner_id = ? AND id = ?", w.owner(), id).Take(&row).Error; err != nil {
			return err
		}
		digest, err := graphCorrectionDigest(row)
		if err != nil {
			return err
		}
		receipt.NewSubjects = append(receipt.NewSubjects, graphCorrectionSubject{ID: id, Digest: digest})
	}
	return nil
}

func (w *graphCorrectionWriter) hideUndoneSubjects(subjects []graphCorrectionSubject) error {
	for _, subject := range subjects {
		var row GraphSubject
		err := w.tx.Where("owner_id = ? AND id = ?", w.owner(), subject.ID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		digest, err := graphCorrectionDigest(row)
		if err != nil {
			return err
		}
		if digest != subject.Digest {
			continue
		}
		if err := w.tx.Model(&GraphSubject{}).Where("owner_id = ? AND id = ? AND version = ?", w.owner(), row.ID, row.Version).
			UpdateColumn("hidden_by_correction_undo", true).Error; err != nil {
			return err
		}
	}
	return nil
}

func graphCorrectionEvidence(tx *gorm.DB, owner string, source *graph.CorrectionSource) ([]graph.Evidence, error) {
	if source == nil {
		return nil, nil
	}
	var event Event
	err := tx.Model(&Event{}).Select("events.*").Joins("JOIN turns ON turns.id = events.turn_id AND turns.thread_id = events.thread_id").
		Where("events.thread_id = ? AND events.turn_id = ? AND events.seq = ? AND NOT events.work_record_payload AND NOT turns.graph_replay",
			owner, source.TurnID, source.Seq).
		Where("events.kind IN ?", []string{"user_message", "steer", "ask_user_answer", "agent_message", "done"}).Take(&event).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: the selected chat source is unavailable for this task", graph.ErrInvalid)
	}
	if err != nil {
		return nil, err
	}
	if event.Err != "" || (event.SourceThreadID != "" && event.SourceThreadID != owner) || !utf8.ValidString(event.Text) {
		return nil, fmt.Errorf("%w: the selected event is not an original chat source for this task", graph.ErrInvalid)
	}
	digest := graphTextSHA(event.Text)
	if source.EventSHA256 != "" && !strings.EqualFold(source.EventSHA256, digest) {
		return nil, fmt.Errorf("%w: the selected event changed", graph.ErrConflict)
	}
	start, end := 0, 0
	if source.StartByte == nil {
		start = strings.Index(event.Text, source.Quote)
		if start < 0 || strings.Contains(event.Text[start+1:], source.Quote) {
			return nil, fmt.Errorf("%w: select one exact occurrence of the quote", graph.ErrInvalid)
		}
		end = start + len(source.Quote)
	} else {
		start, end = *source.StartByte, *source.EndByte
		if end > len(event.Text) || event.Text[start:end] != source.Quote {
			return nil, fmt.Errorf("%w: the selected bytes no longer match the original chat", graph.ErrConflict)
		}
	}
	return []graph.Evidence{{ThreadID: owner, TurnID: event.TurnID, Seq: event.Seq,
		Span: &graph.EvidenceSpan{Start: start, End: end, SHA256: graphTextSHA(source.Quote), EventSHA256: digest}}}, nil
}
