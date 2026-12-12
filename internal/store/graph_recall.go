package store

import (
	"context"
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

type MergedGraphRecords struct {
	View     GraphView
	Versions map[string]int64
	Threads  map[string]bool
}

func (store *Store) MergedGraph(ctx context.Context, projectID string) (MergedGraphRecords, error) {
	var out MergedGraphRecords
	err := store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return out.read(tx, projectID)
	})
	if err != nil {
		return MergedGraphRecords{}, err
	}
	return out, nil
}

func (out *MergedGraphRecords) read(tx *gorm.DB, projectID string) error {
	var merges []GraphRevision
	err := tx.Select("thread_id", "payload").
		Where("owner_id = ? AND request_key LIKE 'merge:%'", projectID).
		Order("revision DESC").Limit(64).Find(&merges).Error
	if err != nil || len(merges) == 0 {
		return err
	}
	out.Threads = make(map[string]bool)
	out.Versions = make(map[string]int64)
	out.View.OwnerID = projectID
	for _, merge := range merges {
		var batch graph.Result
		if err := json.Unmarshal([]byte(merge.Payload), &batch); err != nil {
			return err
		}
		out.Threads[merge.ThreadID] = true
		for _, subject := range batch.Subjects {
			out.Versions[subject.ID] = max(out.Versions[subject.ID], subject.Version)
		}
		for _, link := range batch.Links {
			if link.Created && link.Version == 0 {
				link.Version = 1
			}
			out.Versions[link.ID] = max(out.Versions[link.ID], link.Version)
		}
	}
	curation, err := curateGraph(tx, projectID)
	if err != nil {
		return err
	}
	versions, _ := json.Marshal(out.Versions)
	candidates := func(status string) *gorm.DB {
		return tx.Where("owner_id = ? AND status = ?", projectID, status).
			Where("(id, version) IN (SELECT key, value FROM json_each(?))", string(versions)).
			Omit("attrs", "history").Limit(GraphMaxRows)
	}
	if err := curation.subjects(candidates(graph.StatusConfirmed)).
		Order("updated_at DESC, id").Find(&out.View.Subjects).Error; err != nil {
		return err
	}
	ids := make([]string, len(out.View.Subjects))
	for index, subject := range out.View.Subjects {
		ids[index] = subject.ID
	}
	ids = curation.withAliases(ids)
	if err := curation.links(candidates(graph.LinkCurrent)).
		Where("from_id IN ? AND to_id IN ?", ids, ids).
		Order("created_at DESC, id").Find(&out.View.Links).Error; err != nil {
		return err
	}
	if err := markUnverifiedLegacyReplayLinks(tx, projectID, out.View.Links); err != nil {
		return err
	}
	out.View.Links = curation.graphLinks(out.View.Links)
	return markGraphEvidence(tx, &out.View)
}
