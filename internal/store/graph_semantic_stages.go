package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// GraphSemanticStage identifies a checkpoint in an explicit enrichment replay.
type GraphSemanticStage string

const (
	graphSemanticStageReceiptPrefix = "graph-semantic-stage:"
	// GraphSemanticBasicMode is the stored turn mode for two-step enrichment.
	GraphSemanticBasicMode                        = "semantic_basic"
	GraphSemanticSubjects      GraphSemanticStage = "subjects"
	GraphSemanticRelationships GraphSemanticStage = "relationships"
)

func graphSemanticStageKey(owner string, sourceID uint, stage GraphSemanticStage) string {
	return fmt.Sprintf("%s%s:%d:%s", graphSemanticStageReceiptPrefix, owner, sourceID, stage)
}

// GraphSemanticStageResult returns the completed stage for the original event.
// A relationship failure leaves the earlier subject checkpoint available.
func (s *Store) GraphSemanticStageResult(ctx context.Context, owner string, sourceID uint, stage GraphSemanticStage) (graph.Result, bool, error) {
	return graphSemanticStageResult(s.db.WithContext(ctx), owner, graphSemanticStageKey(owner, sourceID, stage))
}

func graphSemanticStageResult(tx *gorm.DB, owner, key string) (graph.Result, bool, error) {
	var row GraphRevision
	err := tx.Take(&row, "owner_id = ? AND request_key = ?", owner, key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return graph.Result{}, false, nil
	}
	if err != nil {
		return graph.Result{}, false, err
	}
	var result graph.Result
	if err := json.Unmarshal([]byte(row.Payload), &result); err != nil {
		return graph.Result{}, false, fmt.Errorf("store: read graph semantic stage: %w", err)
	}
	return result, true, nil
}

// Partial writes have item receipts even before the stage can be marked done.
// Reconstruct all approved items because the retry may supply only omissions.
func graphSemanticStageItems(tx *gorm.DB, owner, key string) (graph.Result, error) {
	var rows []GraphRevision
	prefix := key + ":"
	if err := tx.Select("payload").Where("owner_id = ? AND substr(request_key, 1, length(?)) = ?", owner, prefix, prefix).
		Order("revision").Find(&rows).Error; err != nil {
		return graph.Result{}, err
	}
	var result graph.Result
	subjects, links := map[string]int{}, map[string]int{}
	for _, row := range rows {
		var item graph.Result
		if err := json.Unmarshal([]byte(row.Payload), &item); err != nil {
			return graph.Result{}, fmt.Errorf("store: read reported semantic item: %w", err)
		}
		for _, subject := range item.Subjects {
			if index, found := subjects[subject.ID]; found {
				result.Subjects[index] = subject
			} else {
				subjects[subject.ID] = len(result.Subjects)
				result.Subjects = append(result.Subjects, subject)
			}
		}
		for _, link := range item.Links {
			if index, found := links[link.ID]; found {
				result.Links[index] = link
			} else {
				links[link.ID] = len(result.Links)
				result.Links = append(result.Links, link)
			}
		}
	}
	return result, nil
}

// ApplyGraphSemanticStage writes independent proposals using the normal graph
// writer. A refused item leaves its siblings available. The completed stage
// receipt, including one with an empty result, is committed with those items.
// A retry can reuse any previously saved item from an incomplete stage.
func (s *Store) ApplyGraphSemanticStage(ctx context.Context, caller GraphCaller, sourceID uint, source GraphCitationSource,
	stage GraphSemanticStage, batches []graph.Batch, complete bool,
) (result graph.Result, rejected int, written bool, err error) {
	cat, err := graph.Default()
	if err != nil {
		return result, 0, false, err
	}
	key := graphSemanticStageKey(caller.ThreadID, sourceID, stage)
	if stage != GraphSemanticSubjects && stage != GraphSemanticRelationships {
		return result, 0, false, fmt.Errorf("%w: unknown semantic stage", graph.ErrInvalid)
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := graphOwnerCheck(tx, caller); err != nil {
			return err
		}
		var event Event
		if err := tx.Model(&Event{}).Select("events.text").
			Joins("JOIN turns original ON original.id = events.turn_id AND original.thread_id = events.thread_id").
			Joins("JOIN turns replay ON replay.id = ? AND replay.thread_id = original.thread_id", caller.TurnID).
			Where(`events.id = ? AND events.thread_id = ? AND events.turn_id = ? AND events.seq = ?
				AND events.kind IN ('done', 'agent_message') AND NOT events.work_record_payload
				AND original.status = ? AND NOT original.graph_replay AND original.seq < replay.seq
				AND replay.graph_replay AND replay.graph_replay_mode = ?`, sourceID, caller.ThreadID, source.TurnID, source.Seq, TurnDone, GraphSemanticBasicMode).
			Take(&event).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("%w: semantic stage source is unavailable", graph.ErrInvalid)
			}
			return err
		}
		if source.ThreadID != caller.ThreadID || source.Start < 0 || source.Start > len(event.Text) ||
			len(source.Text) > len(event.Text)-source.Start || event.Text[source.Start:source.Start+len(source.Text)] != source.Text {
			return fmt.Errorf("%w: semantic stage source has changed", graph.ErrInvalid)
		}
		previous, found, err := graphSemanticStageResult(tx, caller.ThreadID, key)
		if err != nil || found {
			result = previous
			return err
		}
		var endpoints map[string]bool
		if stage == GraphSemanticRelationships {
			key := graphSemanticStageKey(caller.ThreadID, sourceID, GraphSemanticSubjects)
			subjects, finished, err := graphSemanticStageResult(tx, caller.ThreadID, key)
			if err != nil {
				return err
			}
			if complete && !finished {
				return fmt.Errorf("%w: the semantic subject stage is unfinished", graph.ErrConflict)
			}
			if !finished && len(batches) != 0 {
				// A partially accepted subject stage may still link siblings it
				// already wrote. Scope each endpoint to a durable item receipt.
				subjects, err = graphSemanticStageItems(tx, caller.ThreadID, key)
				if err != nil {
					return err
				}
			}
			endpoints = make(map[string]bool, len(subjects.Subjects))
			for _, subject := range subjects.Subjects {
				endpoints[subject.ID] = true
			}
		}
		caller.CitationSources = map[int64]GraphCitationSource{source.Seq: source}
		caller.SemanticSettlementTurnID = source.TurnID
		for _, batch := range batches {
			if err := batch.Valid(); err != nil {
				return err
			}
			if !batch.StrictEvidence || len(batch.Todos)+len(batch.LinkEdits) != 0 ||
				(stage == GraphSemanticSubjects && (len(batch.Subjects) != 1 || len(batch.Links) != 0)) ||
				(stage == GraphSemanticRelationships && (len(batch.Links) != 1 || len(batch.Subjects) != 0)) {
				return fmt.Errorf("%w: invalid items in semantic stage", graph.ErrInvalid)
			}
			if stage == GraphSemanticRelationships && (!endpoints[batch.Links[0].From] || !endpoints[batch.Links[0].To]) {
				rejected++
				continue
			}
			hash, err := HashGraphBatch(batch)
			if err != nil {
				return err
			}
			caller.ReceiptKey, caller.ReceiptHash = key+":"+hash, hash
			var replayed bool
			err = tx.Transaction(func(itemTx *gorm.DB) error {
				var err error
				_, replayed, err = applyGraph(itemTx, cat, caller, batch)
				return err
			})
			if errors.Is(err, graph.ErrInvalid) || errors.Is(err, graph.ErrConflict) {
				rejected++
				continue
			}
			if err != nil {
				return err
			}
			written = written || !replayed
		}
		result, err = graphSemanticStageItems(tx, caller.ThreadID, key)
		if err != nil {
			return err
		}
		if rejected != 0 || !complete {
			return nil
		}
		revision, err := graphRevision(tx, caller.ThreadID)
		if err != nil {
			return err
		}
		result.Revision = revision + 1
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return tx.Create(&GraphRevision{OwnerID: caller.ThreadID, ThreadID: caller.ThreadID, Revision: result.Revision,
			RequestKey: &key, RequestHash: graphTextSHA(event.Text), Payload: string(payload), CreatedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		return graph.Result{}, 0, false, fmt.Errorf("store: write graph semantic stage: %w", err)
	}
	return result, rejected, written, nil
}
