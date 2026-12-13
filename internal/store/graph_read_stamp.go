package store

import (
	"context"
	"crypto/sha256"
	"fmt"
)

func (s *Store) GraphReadStamp(ctx context.Context, owner string, project bool) (string, error) {
	sources := "SELECT ? AS thread_id"
	lastEvent := ""
	if project {
		sources = "SELECT DISTINCT thread_id FROM graph_revisions WHERE owner_id = ?"
		lastEvent = ", (SELECT id FROM events WHERE thread_id = src.thread_id ORDER BY seq DESC LIMIT 1)"
	}
	var stamp string
	err := s.db.WithContext(ctx).Raw(`
		WITH sources AS (`+sources+`)
		SELECT json_array((SELECT COALESCE(MAX(revision),0) FROM graph_revisions WHERE owner_id = ?),
			json_group_array(json_array(src.thread_id, th.task_workspace,
				(SELECT id FROM events WHERE thread_id = src.thread_id AND kind = 'tool_call' ORDER BY seq DESC LIMIT 1),
				(SELECT id FROM events WHERE thread_id = src.thread_id AND kind = 'tool_result' ORDER BY seq DESC LIMIT 1),
				(SELECT id FROM events WHERE thread_id = src.thread_id AND kind = 'user_message' ORDER BY seq DESC LIMIT 1),
				(SELECT id FROM events WHERE thread_id = src.thread_id AND kind = 'steer' ORDER BY seq DESC LIMIT 1)
				`+lastEvent+`)))
		FROM sources src LEFT JOIN threads th ON th.id = src.thread_id`, owner, owner).Row().Scan(&stamp)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(owner+"\x00"+stamp))), nil
}
