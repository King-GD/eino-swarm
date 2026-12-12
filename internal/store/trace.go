package store

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

type TurnTrace struct {
	Turn            Turn      `json:"turn"`
	Events          []Event   `json:"events"`
	Calls           []LLMCall `json:"llm_calls"`
	GraphUnrecorded *int      `json:"graph_unrecorded,omitempty"`
}

func (s *Store) ReadTurnTrace(ctx context.Context, turnID string) (*TurnTrace, error) {
	var trace TurnTrace
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&trace.Turn, "id = ?", turnID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("store: get trace turn: %w", err)
		}
		threadID := trace.Turn.ThreadID
		scope := tx.Where("thread_id = ? AND turn_id = ?", threadID, turnID).Session(&gorm.Session{})
		if err := scope.Order("seq asc").Find(&trace.Events).Error; err != nil {
			return fmt.Errorf("store: list trace events: %w", err)
		}
		if err := scope.Order("id asc").Find(&trace.Calls).Error; err != nil {
			return fmt.Errorf("store: list trace model calls: %w", err)
		}
		if trace.Turn.GraphTools {
			count, err := graphUnrecorded(tx, threadID, turnID)
			if err != nil {
				return fmt.Errorf("store: count trace graph omissions: %w", err)
			}
			trace.GraphUnrecorded = &count
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &trace, nil
}
