package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
)

// ListRecentManagerOutput returns the newest nonblank manager messages in
// chronological order. Legacy rows can omit or pad the manager ID.
func (s *Store) ListRecentManagerOutput(ctx context.Context, threadID, turnID, managerID string, limit int) ([]Event, error) {
	var events []Event
	err := s.db.WithContext(ctx).Table("events INDEXED BY idx_evt_thread_turn_kind_seq").
		Select("seq", "turn_id", "kind", "agent_id", "text").
		Where("thread_id = ? AND turn_id = ? AND kind = 'agent_message' AND seq > 0", threadID, turnID).
		Where("trim(COALESCE(agent_id, ''), ?) IN ('', ?) AND trim(text, ?) <> ''", replayWhitespace, managerID, replayWhitespace).
		Order("seq DESC").Limit(limit).Find(&events).Error
	if err != nil {
		return nil, fmt.Errorf("store: list recent manager output: %w", err)
	}
	slices.Reverse(events)
	return events, nil
}

// HasTurnToolCall tests the tool calls of a single turn in sequence order,
// stopping as soon as a call matches.
func (s *Store) HasTurnToolCall(ctx context.Context, threadID, turnID string, matches func(string) bool) (bool, error) {
	rows, err := s.db.WithContext(ctx).Table("events INDEXED BY idx_evt_thread_turn_kind_seq").
		Select("text").Where("thread_id = ? AND turn_id = ? AND kind = 'tool_call' AND seq > 0", threadID, turnID).
		Order("seq ASC").Rows()
	if err != nil {
		return false, fmt.Errorf("store: query turn tool calls: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var body sql.NullString
		if err := rows.Scan(&body); err != nil {
			return false, fmt.Errorf("store: scan turn tool call: %w", err)
		}
		matched := matches(body.String)
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("store: read turn tool calls: %w", err)
	}
	return false, ctx.Err()
}

// ReadSteerWithRetractions returns the selected steer and the conversation's
// retraction receipts from one read snapshot. Callers interpret legacy receipts.
func (s *Store) ReadSteerWithRetractions(ctx context.Context, threadID, turnID string, seq int64) (Event, []Event, error) {
	var steer Event
	var receipts []Event
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Table("events INDEXED BY idx_evt_thread_turn_kind_seq").
			Select("thread_id", "turn_id", "seq", "kind", "text", "images").
			Where("thread_id = ? AND turn_id = ? AND kind = 'steer' AND seq = ? AND seq > 0", threadID, turnID, seq).
			Take(&steer).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("select steer: %w", err)
		}
		return tx.Table("events INDEXED BY idx_evt_thread_kind_seq").Select("seq", "kind", "text").
			Where("thread_id = ? AND kind = 'steer_retracted' AND seq > 0", threadID).
			Order("seq ASC").Find(&receipts).Error
	}, &sql.TxOptions{ReadOnly: true})
	if errors.Is(err, ErrNotFound) {
		return Event{}, nil, ErrNotFound
	}
	if err != nil {
		return Event{}, nil, fmt.Errorf("store: read steer with retractions: %w", err)
	}
	return steer, receipts, nil
}
