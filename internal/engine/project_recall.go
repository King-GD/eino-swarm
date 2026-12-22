package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func (engine *Engine) projectRecallRecords(projectID string) []memory.RecallRecord {
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	merged, err := engine.store.MergedGraph(ctx, projectID)
	if err != nil {
		engine.log.Warn("project graph recall unavailable", "project", projectID, "err", err)
		return nil
	}
	return citedProjectRecords(merged)
}

func citedProjectRecords(merged store.MergedGraphRecords) []memory.RecallRecord {
	source := func(id string, version int64, citations []graph.Evidence) string {
		if version == 0 || merged.Versions[id] != version {
			return ""
		}
		for _, citation := range citations {
			if !citation.Unavailable && citation.URL == "" && merged.Threads[citation.ThreadID] && citation.TurnID != "" && citation.Seq > 0 {
				return fmt.Sprintf("%s@%d %s/%s#%d", id, version, citation.ThreadID, citation.TurnID, citation.Seq)
			}
		}
		return ""
	}
	var records []memory.RecallRecord
	confirmed := map[string]string{}
	for _, subject := range merged.View.Subjects {
		if subject.Status != graph.StatusConfirmed {
			continue
		}
		if ref := source(subject.ID, subject.Version, subject.Evidence); ref != "" {
			confirmed[subject.ID] = subject.Name
			records = append(records, memory.RecallRecord{Source: ref, Text: subject.Kind + ": " + subject.Name})
		}
	}
	for _, link := range merged.View.Links {
		from, to := confirmed[link.FromID], confirmed[link.ToID]
		if from == "" || to == "" || link.Status != graph.LinkCurrent || link.UnverifiedLegacyReplay || link.Rel == replayRecordedWith {
			continue
		}
		if ref := source(link.ID, link.Version, link.Evidence); ref != "" {
			records = append(records, memory.RecallRecord{Source: ref, Text: from + " → " + link.Rel + " → " + to, Relation: link.Rel})
		}
	}
	return records
}
