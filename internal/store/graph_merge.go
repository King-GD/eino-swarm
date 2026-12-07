package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GraphMergeResult identifies the project revision after the request settles.
type GraphMergeResult struct {
	OwnerID  string `json:"owner_id"`
	Revision int64  `json:"revision"`
	Changed  bool   `json:"changed"`
}

// MergeTaskGraph copies the committed task snapshot into its current project.
// Membership, the snapshot and all project writes share one transaction.
func (s *Store) MergeTaskGraph(ctx context.Context, threadID, projectID string) (GraphMergeResult, error) {
	if projectID == "" {
		return GraphMergeResult{}, fmt.Errorf("%w: select the task's project before merging", graph.ErrInvalid)
	}
	result := GraphMergeResult{OwnerID: projectID}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var task Thread
		if err := tx.Select("id", "project_id").Take(&task, "id = ?", threadID).Error; err != nil {
			return err
		}
		if task.ProjectID != projectID {
			return fmt.Errorf("%w: the task's project changed; review the destination before merging", graph.ErrConflict)
		}
		var project Project
		if err := tx.Select("id").Take(&project, "id = ?", projectID).Error; err != nil {
			return err
		}
		return mergeTaskGraph(tx, task.ID, &result)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	if err != nil {
		return GraphMergeResult{}, fmt.Errorf("store: merge task graph: %w", err)
	}
	return result, nil
}

func mergeTaskGraph(tx *gorm.DB, threadID string, result *GraphMergeResult) error {
	projectID := result.OwnerID
	sourceRev, err := graphRevision(tx, threadID)
	if err != nil {
		return err
	}
	result.Revision, err = graphRevision(tx, projectID)
	if err != nil || sourceRev == 0 {
		return err
	}
	digest := sha256.Sum256(fmt.Appendf(nil, "%q/%q/%d", projectID, threadID, sourceRev))
	receipt := fmt.Sprintf("merge:%x", digest)
	var applied int64
	if err := tx.Model(&GraphRevision{}).Where("request_key = ?", receipt).Count(&applied).Error; err != nil || applied > 0 {
		return err
	}

	var subjects []GraphSubject
	var todos []GraphTodo
	var links []GraphLink
	curation, err := curateGraph(tx, threadID)
	if err != nil {
		return err
	}
	if err := curation.subjects(tx.Where("owner_id = ?", threadID)).Order("created_at, id").Find(&subjects).Error; err != nil {
		return err
	}
	if err := tx.Where("owner_id = ?", threadID).Order("position, id").Find(&todos).Error; err != nil {
		return err
	}
	if err := curation.links(graphLinksWithHistory(tx, false)).Where("owner_id = ?", threadID).Order("created_at, id").Find(&links).Error; err != nil {
		return err
	}
	curation.detachTodos(todos)
	if err := markUnverifiedLegacyReplayLinks(tx, threadID, links); err != nil {
		return err
	}
	links = slices.DeleteFunc(links, func(link GraphLink) bool { return link.UnverifiedLegacyReplay })
	links = curation.graphLinks(links)
	if len(subjects)+len(todos)+len(links) == 0 {
		return nil
	}

	w := &graphWriter{
		tx: tx, cat: graph.MustDefault(), ownerID: projectID, now: time.Now().UTC(),
		subjectRefs: make(map[string]string, len(subjects)),
	}
	todoIDs := make(map[string]string, len(todos))
	for _, todo := range todos {
		sum := sha256.Sum256(fmt.Appendf(nil, "%q/%q", projectID, todo.ID))
		todoIDs[todo.ID] = fmt.Sprintf("td_%x", sum[:16])
	}

	for _, subject := range subjects {
		w.caller = GraphCaller{ThreadID: subject.ThreadID, TurnID: subject.TurnID, AgentID: subject.AgentID, Generation: subject.Generation}
		w.evidence = subject.Evidence
		row, err := w.subject(graph.SubjectInput{Ref: subject.ID, Kind: subject.Kind, Attrs: subject.Attrs, Status: subject.Status})
		if err != nil {
			return err
		}
		if todoID := todoIDs[subject.FoundByTodo]; row.Created && todoID != "" {
			if err := tx.Model(&GraphSubject{}).Where("id = ?", row.ID).UpdateColumn("found_by_todo", todoID).Error; err != nil {
				return err
			}
		}
		w.result.Subjects = append(w.result.Subjects, row)
	}
	if err := w.mergeTaskGraphTodos(todos, todoIDs); err != nil {
		return err
	}
	for _, link := range links {
		w.caller = GraphCaller{ThreadID: link.ThreadID, TurnID: link.TurnID, AgentID: link.AgentID, Generation: link.Generation}
		w.evidence = link.Evidence
		from, to := w.subjectRefs[link.FromID], w.subjectRefs[link.ToID]
		if from == "" || to == "" {
			return fmt.Errorf("%w: a task link is missing an endpoint", graph.ErrInvalid)
		}
		row, err := w.writeLink(from, to, link.Rel, link.Attrs, nil)
		if err != nil {
			return err
		}
		if todoID := todoIDs[link.FoundByTodo]; row.Created && todoID != "" {
			if err := tx.Model(&GraphLink{}).Where("id = ?", row.ID).UpdateColumn("found_by_todo", todoID).Error; err != nil {
				return err
			}
		}
		w.result.Links = append(w.result.Links, row)
	}

	w.caller = GraphCaller{ThreadID: threadID, ReceiptKey: receipt}
	if err := w.commit(&w.result); err != nil {
		return err
	}
	result.Revision, result.Changed = w.result.Revision, true
	return nil
}

func (w *graphWriter) mergeTaskGraphTodos(todos []GraphTodo, todoIDs map[string]string) error {
	if len(todos) == 0 {
		return nil
	}
	var position int
	if err := w.tx.Model(&GraphTodo{}).Where("owner_id = ?", w.owner()).
		Select("COALESCE(MAX(position) + 1, 0)").Scan(&position).Error; err != nil {
		return err
	}
	refresh := clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"title", "about", "status", "result", "evidence", "origin_evidence", "version", "settled_at",
			"updated_at", "updated_thread_id", "updated_turn_id", "updated_by", "updated_generation",
		}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "excluded.version > graph_todos.version"}}},
	}
	for _, todo := range todos {
		todo.ID, todo.OwnerID, todo.About = todoIDs[todo.ID], w.owner(), w.subjectRefs[todo.About]
		todo.Position = position
		write := w.tx.Clauses(refresh, clause.Returning{Columns: []clause.Column{{Name: "position"}}}).Create(&todo)
		if write.Error != nil {
			return write.Error
		}
		w.result.Todos = append(w.result.Todos, graph.TodoResult{ID: todo.ID})
		// Only an insert returns the next free position.
		if write.RowsAffected > 0 && todo.Position == position {
			position++
		}
	}
	return nil
}
