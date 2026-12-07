package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// Page limits for graph reads. The model reads pages; the panel reads the
// whole graph up to GraphMaxRows and is told when there is more.
const (
	GraphDefaultPage = 50
	GraphMaxRows     = 2000
)

// ErrGraphNotFound means a subject id is not in this owner's graph.
var ErrGraphNotFound = fmt.Errorf("%w: no such subject here", ErrNotFound)

// GraphQuery selects what ReadGraph returns. With nothing set it returns a
// page of subjects, newest change first.
type GraphQuery struct {
	// ID returns one subject with its links, the subjects they reach and the
	// to-dos about it.
	ID string
	// All returns subjects, their links and the to-dos in one snapshot, as the
	// panel draws them.
	All bool
	// Preview opts the panel into the engine's transient, unfiltered picture.
	Preview bool
	// IncludeHistory also returns superseded records and earlier link versions.
	IncludeHistory bool
	// IncludeSupersededTodos shows terminal task states without bringing back old edges.
	IncludeSupersededTodos bool
	// Todos returns the ordered list, optionally filtered by Status.
	Todos  bool
	Status string
	// Text matches subject names and identity keys.
	Text string
	// Offset and Limit page subjects or to-dos. A zero Limit means the default
	// page; a negative Limit means everything up to GraphMaxRows.
	Offset, Limit int
}

// GraphView is a read result. Attribute values are exactly as stored,
// including credentials; callers redact for every reader but the model's
// by-id read.
type GraphView struct {
	OwnerID  string         `json:"owner_id"`
	Revision int64          `json:"revision"`
	Subjects []GraphSubject `json:"subjects"`
	Links    []GraphLink    `json:"links"`
	Todos    []GraphTodo    `json:"todos"`
	// Total is the number of rows the query matched before paging.
	Total int `json:"total"`
	// More is true when rows remain after this page.
	More bool `json:"more"`
}

// GraphRevisionOf is the owner's latest revision, 0 for an empty graph.
func (s *Store) GraphRevisionOf(ctx context.Context, ownerID string) (int64, error) {
	return graphRevision(s.db.WithContext(ctx), ownerID)
}

func graphRevision(tx *gorm.DB, ownerID string) (int64, error) {
	var rev int64
	err := tx.Model(&GraphRevision{}).Where("owner_id = ?", ownerID).Select("COALESCE(MAX(revision), 0)").Scan(&rev).Error
	return rev, err
}

func pageOf(q GraphQuery) (offset, limit int) {
	offset, limit = max(q.Offset, 0), q.Limit
	switch {
	case limit == 0:
		limit = GraphDefaultPage
	case limit < 0 || limit > GraphMaxRows:
		limit = GraphMaxRows
	}
	return offset, limit
}

// ReadGraph reads one owner's graph in a single consistent snapshot.
func (s *Store) ReadGraph(ctx context.Context, ownerID string, q GraphQuery) (GraphView, error) {
	view := GraphView{OwnerID: ownerID, Subjects: []GraphSubject{}, Links: []GraphLink{}, Todos: []GraphTodo{}}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if view.Revision, err = graphRevision(tx, ownerID); err != nil {
			return err
		}
		curation, err := curateGraphWithHistory(tx, ownerID, q.IncludeHistory)
		if err != nil {
			return err
		}
		switch {
		case q.ID != "":
			err = readGraphSubject(tx, ownerID, q, &view, curation)
		case q.Todos:
			err = readGraphTodos(tx, ownerID, q, &view)
		case q.All:
			if err := readGraphSubjects(tx, ownerID, q, &view, curation); err != nil {
				return err
			}
			more, total := view.More, view.Total
			if err := readGraphTodos(tx, ownerID, GraphQuery{Limit: q.Limit, IncludeHistory: q.IncludeHistory, IncludeSupersededTodos: q.IncludeSupersededTodos}, &view); err != nil {
				return err
			}
			// Total and More describe the subjects; the to-do page is bounded alike.
			view.Total, view.More = total, more || view.More
		default:
			err = readGraphSubjects(tx, ownerID, q, &view, curation)
		}
		if err != nil {
			return err
		}
		curation.detachTodos(view.Todos)
		return markGraphEvidence(tx, &view)
	})
	if err != nil {
		return GraphView{}, err
	}
	return view, nil
}

func readGraphTodos(tx *gorm.DB, ownerID string, q GraphQuery, view *GraphView) error {
	query := tx.Model(&GraphTodo{}).Where("owner_id = ?", ownerID)
	if q.Status != "" {
		query = query.Where("status = ?", q.Status)
	} else if !q.IncludeHistory && !q.IncludeSupersededTodos {
		query = query.Where("status <> ?", graph.TodoSuperseded)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	offset, limit := pageOf(q)
	if err := query.Order("position, created_at, id").Offset(offset).Limit(limit).Find(&view.Todos).Error; err != nil {
		return err
	}
	view.Total, view.More = int(total), offset+len(view.Todos) < int(total)
	return nil
}

func readGraphSubjects(tx *gorm.DB, ownerID string, q GraphQuery, view *GraphView, c graphCuration) error {
	query := c.subjects(tx.Model(&GraphSubject{}).Where("owner_id = ?", ownerID))
	if text := strings.ToLower(strings.TrimSpace(q.Text)); text != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
		query = query.Where(`LOWER(name) LIKE ? ESCAPE '\' OR id IN (
			SELECT subject_id FROM graph_subject_keys WHERE owner_id = ? AND LOWER(value) LIKE ? ESCAPE '\')`, like, ownerID, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	offset, limit := pageOf(q)
	if err := query.Order("updated_at DESC, id").Offset(offset).Limit(limit).Find(&view.Subjects).Error; err != nil {
		return err
	}
	view.Total, view.More = int(total), offset+len(view.Subjects) < int(total)
	if len(view.Subjects) == 0 {
		return nil
	}
	ids := make([]string, len(view.Subjects))
	for i, sj := range view.Subjects {
		ids[i] = sj.ID
	}
	ids = c.withAliases(ids)
	if err := c.links(graphLinksWithHistory(tx, q.IncludeHistory)).Where("owner_id = ? AND from_id IN ? AND to_id IN ?", ownerID, ids, ids).
		Order("created_at, id").Find(&view.Links).Error; err != nil {
		return err
	}
	if err := markUnverifiedLegacyReplayLinks(tx, ownerID, view.Links); err != nil {
		return err
	}
	view.Links = c.graphLinks(view.Links)
	return nil
}

func readGraphSubject(tx *gorm.DB, ownerID string, q GraphQuery, view *GraphView, c graphCuration) error {
	id := c.canonicalID(q.ID)
	if c.excluded[id] {
		return ErrGraphNotFound
	}
	var subject GraphSubject
	if err := tx.Take(&subject, "id = ? AND owner_id = ?", id, ownerID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrGraphNotFound
		}
		return err
	}
	selected := c.withAliases([]string{id})
	linkQuery := c.links(graphLinksWithHistory(tx, q.IncludeHistory)).Where("owner_id = ? AND (from_id IN ? OR to_id IN ?)", ownerID, selected, selected)
	if c.hidden != "" {
		linkQuery = linkQuery.Where(`from_id NOT IN (SELECT value FROM json_each(?)) AND
			to_id NOT IN (SELECT value FROM json_each(?))`, c.hidden, c.hidden)
	}
	if err := linkQuery.
		Order("created_at, id").Limit(GraphMaxRows).Find(&view.Links).Error; err != nil {
		return err
	}
	if err := markUnverifiedLegacyReplayLinks(tx, ownerID, view.Links); err != nil {
		return err
	}
	view.Links = c.graphLinks(view.Links)
	ids := []string{id}
	for _, l := range view.Links {
		ids = append(ids, l.FromID, l.ToID)
	}
	if err := tx.Where("owner_id = ? AND id IN ?", ownerID, ids).Order("id").Find(&view.Subjects).Error; err != nil {
		return err
	}
	view.Total = len(view.Subjects)
	query := tx.Where("owner_id = ? AND about IN ?", ownerID, selected)
	if !q.IncludeHistory {
		query = query.Where("status <> ?", graph.TodoSuperseded)
	}
	return query.Order("position, created_at, id").Find(&view.Todos).Error
}

func graphLinksWithHistory(tx *gorm.DB, includeHistory bool) *gorm.DB {
	if includeHistory {
		return tx
	}
	return tx.Omit("history").Where("status <> ?", graph.LinkSuperseded)
}

// EarliestGraphSubjectID returns the first candidate anchor by kind and
// name before a local replay has recorded its task link.
func (s *Store) EarliestGraphSubjectID(ctx context.Context, ownerID string) (string, error) {
	var id string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		curation, err := curateGraph(tx, ownerID)
		if err != nil {
			return err
		}
		id, err = earliestGraphSubjectID(tx, ownerID, curation)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("store: read earliest graph subject: %w", err)
	}
	return id, nil
}

func earliestGraphSubjectID(tx *gorm.DB, ownerID string, c graphCuration) (string, error) {
	var row GraphSubject
	err := c.subjects(tx.Select("id").Where("owner_id = ?", ownerID)).
		Order("kind, name, id").Limit(1).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return row.ID, err
}

// GraphSubjectID resolves one identity key to the subject that owns it. An
// unknown key returns an empty id.
func (s *Store) GraphSubjectID(ctx context.Context, ownerID, kind, key, value string) (string, error) {
	var ids []string
	err := graphSubjectKeyMatch(s.db.WithContext(ctx), ownerID, kind, key, value).
		Select("DISTINCT subject_id").Limit(2).Order("subject_id").Scan(&ids).Error
	if err != nil {
		return "", fmt.Errorf("store: read graph subject identity: %w", err)
	}
	if len(ids) > 1 {
		return "", &graph.AmbiguousError{IDs: ids}
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	return "", nil
}
