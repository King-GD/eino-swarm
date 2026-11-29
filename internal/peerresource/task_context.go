package peerresource

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// ErrAmbiguousTaskContext means the names do not identify a single source.
var ErrAmbiguousTaskContext = errors.New("peer: ambiguous task context")

type taskContextRequest struct {
	ProjectName string `json:"project_name"`
	TaskTitle   string `json:"task_title"`
}

// TaskContext identifies a remote task and contains its recent visible history.
type TaskContext struct {
	Project projectView `json:"project"`
	Task    taskView    `json:"task"`
	History historyPage `json:"history"`
}

func (s *Service) taskContext(ctx context.Context, req taskContextRequest) (TaskContext, error) {
	req.ProjectName = strings.TrimSpace(req.ProjectName)
	req.TaskTitle = strings.TrimSpace(req.TaskTitle)
	if !validLookupName(req.ProjectName) || !validLookupName(req.TaskTitle) {
		return TaskContext{}, badRequest("invalid project or task name")
	}
	var result TaskContext
	err := s.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var projects []projectView
		if err := tx.Model(&store.Project{}).Select("id, name").
			Where("name = ?", req.ProjectName).Limit(2).Find(&projects).Error; err != nil {
			return fmt.Errorf("find peer project: %w", err)
		}
		switch len(projects) {
		case 0:
			return store.ErrNotFound
		case 1:
			result.Project = projects[0]
		default:
			return fmt.Errorf("%w: more than one project has that name", ErrAmbiguousTaskContext)
		}

		var tasks []taskView
		if err := tx.Model(&store.Thread{}).Select("id, project_id, title, archived, last_active_at, "+lastTaskStatus+" AS status").
			Where("project_id = ? AND title = ?", result.Project.ID, req.TaskTitle).Limit(2).Find(&tasks).Error; err != nil {
			return fmt.Errorf("find peer task: %w", err)
		}
		switch len(tasks) {
		case 0:
			return store.ErrNotFound
		case 1:
			result.Task = tasks[0]
		default:
			return fmt.Errorf("%w: more than one task in that project has that title", ErrAmbiguousTaskContext)
		}
		var err error
		result.History, err = readHistory(tx, historyRequest{ThreadID: result.Task.ID, Limit: 12})
		return err
	})
	if err != nil {
		return TaskContext{}, err
	}
	return result, nil
}

func validLookupName(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 400 && !strings.ContainsRune(value, 0)
}
