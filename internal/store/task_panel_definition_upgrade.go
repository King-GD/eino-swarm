package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
	"gorm.io/gorm"
)

// Each entry owns revisions from the previous boundary up to its own boundary.
// The latest previous definition is still stored in the original pair of columns.
type taskPanelDefinitionHistoryEntry struct {
	BeforeRevision int64                `json:"before_revision"`
	Definition     taskpanel.Definition `json:"definition"`
}

func (row TaskPanelRow) definitionHistory() ([]taskPanelDefinitionHistoryEntry, error) {
	var history []taskPanelDefinitionHistoryEntry
	if len(row.DefinitionHistoryJSON) > 0 {
		if err := json.Unmarshal(row.DefinitionHistoryJSON, &history); err != nil {
			return nil, fmt.Errorf("panel definition history: %w", err)
		}
	}
	if row.DefinitionRevision > 0 {
		previous := taskPanelDefinitionHistoryEntry{BeforeRevision: row.DefinitionRevision}
		if err := json.Unmarshal(row.PreviousDefinitionJSON, &previous.Definition); err != nil {
			return nil, fmt.Errorf("panel previous definition: %w", err)
		}
		history = append(history, previous)
	}
	var before int64
	for _, entry := range history {
		if entry.BeforeRevision <= before || entry.BeforeRevision > row.DefinitionRevision || row.DefinitionRevision > row.Revision ||
			entry.Definition.ID != row.PluginID || entry.Definition.Version == "" {
			return nil, fmt.Errorf("%w: panel definition history at revision %d", taskpanel.ErrInvalid, entry.BeforeRevision)
		}
		before = entry.BeforeRevision
	}
	return history, nil
}

func taskPanelDefinitionAt(current taskpanel.Definition, history []taskPanelDefinitionHistoryEntry, revision int64) taskpanel.Definition {
	index := sort.Search(len(history), func(i int) bool { return history[i].BeforeRevision > revision })
	if index == len(history) {
		return current
	}
	return history[index].Definition
}

// UpgradeTaskPanelDefinition swaps a known pinned definition for a compatible
// successor before the database becomes visible to readers or producers.
func (s *Store) UpgradeTaskPanelDefinition(ctx context.Context, previous, current taskpanel.Definition) error {
	if previous.ID != current.ID || previous.Version == current.Version {
		return fmt.Errorf("%w: task panel definition upgrade identity", taskpanel.ErrInvalid)
	}
	if err := taskpanel.ValidateDefinition(current); err != nil {
		return err
	}
	definitionJSON, err := json.Marshal(current)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []TaskPanelRow
		return tx.Select("id", "plugin_id", "revision", "definition_json", "previous_definition_json", "definition_revision", "definition_history_json").
			Where("plugin_id = ? AND CASE WHEN json_valid(definition_json) THEN json_extract(definition_json, '$.version') END = ?", previous.ID, previous.Version).
			FindInBatches(&rows, 128, func(_ *gorm.DB, _ int) error {
				for _, row := range rows {
					var pinned taskpanel.Definition
					decoder := json.NewDecoder(bytes.NewReader(row.DefinitionJSON))
					decoder.DisallowUnknownFields()
					if err := decoder.Decode(&pinned); err != nil || !taskpanel.DefinitionsMatch(pinned, previous) {
						continue
					}
					var projection TaskPanelRow
					if err := tx.Select("state").Take(&projection, "id = ?", row.ID).Error; err != nil {
						return err
					}
					if err := taskpanel.ValidateState(current, projection.State); err != nil {
						continue
					}
					history, err := row.definitionHistory()
					if err != nil {
						return err
					}
					var historyJSON []byte
					if len(history) > 0 {
						historyJSON, err = json.Marshal(history)
						if err != nil {
							return err
						}
					}
					// A new revision forces a full pull without writing a producer event.
					revision := row.Revision + 1
					if err := tx.Model(&TaskPanelRow{}).Where("id = ?", row.ID).UpdateColumns(map[string]any{
						"definition_json":          definitionJSON,
						"definition_history_json":  historyJSON,
						"previous_definition_json": row.DefinitionJSON,
						"definition_revision":      revision,
						"revision":                 revision,
					}).Error; err != nil {
						return err
					}
				}
				return nil
			}).Error
	})
}
