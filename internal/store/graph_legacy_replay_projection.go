package store

import (
	"encoding/json"
	"slices"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// The original creation receipt must establish the replay provenance and
// physical endpoints independently of any read-time identity aliases.
func markUnverifiedLegacyReplayLinks(tx *gorm.DB, ownerID string, links []GraphLink) error {
	var candidates []string
	for _, link := range links {
		if link.Status != graph.LinkCurrent || link.Version != 1 || link.FoundByTodo != "" ||
			link.TurnID == "" || link.ThreadID == "" {
			continue
		}
		// Agent replay recorded the writer's agent. The older semantic
		// writer did not, and instead identifies the source in its receipt.
		if len(link.Evidence) == 0 && link.AgentID == "" {
			continue
		}
		if slices.ContainsFunc(link.Evidence, func(ev graph.Evidence) bool {
			return ev.ThreadID != link.ThreadID || ev.TurnID == "" || ev.Seq <= 0 ||
				ev.Span != nil || ev.URL != "" || ev.Unavailable
		}) {
			continue
		}
		candidates = append(candidates, link.ID)
	}
	if len(candidates) == 0 {
		return nil
	}
	ids, _ := json.Marshal(candidates) // Strings always marshal.
	var matched []string
	// Scan the owner's relevant receipts once for the requested links. Do not
	// select receipt contents into the graph view or read conversation bodies.
	if err := tx.Raw(`
		WITH candidate_links AS (
			SELECT l.id, l.thread_id, l.from_id, l.to_id, l.rel, l.evidence, t.seq AS writer_seq,
				COALESCE(json_array_length(l.evidence), 0) > 0 AS has_refs
			FROM graph_links l
			LEFT JOIN turns t ON t.id = l.turn_id
			WHERE l.owner_id = ? AND l.id IN (SELECT value FROM json_each(?))
				AND COALESCE(l.history, '[]') IN ('[]', 'null')
				AND (
					(COALESCE(json_array_length(l.evidence), 0) = 0 AND t.thread_id = l.thread_id
						AND t.graph_replay AND COALESCE(t.graph_replay_mode, '') = '')
					OR (json_array_length(l.evidence) > 0 AND (
						t.id IS NULL OR (t.thread_id = l.thread_id AND t.graph_replay AND t.graph_replay_mode = 'semantic')))
				)
		), recap_refs AS (
			SELECT l.id AS link_id,
				CASE WHEN source.id IS NOT NULL AND NOT source.graph_replay AND source.status = 'done'
					AND (l.writer_seq IS NULL OR source.seq < l.writer_seq) THEN e.id END AS event_id
			FROM candidate_links l
			JOIN json_each(l.evidence) c
			LEFT JOIN events e ON e.thread_id = l.thread_id
				AND e.turn_id = json_extract(c.value, '$.turn_id') AND e.seq = json_extract(c.value, '$.seq')
				AND e.kind = 'done' AND NOT e.work_record_payload AND COALESCE(e.err, '') = ''
				AND COALESCE(e.agent_id, '') IN ('', ?)
			LEFT JOIN turns source ON source.thread_id = e.thread_id AND source.id = e.turn_id
			WHERE l.has_refs
		), receipts AS (
			SELECT r.thread_id, r.revision, r.request_key,
				CASE WHEN json_valid(r.payload) THEN r.payload ELSE '{}' END AS payload
			FROM graph_revisions r
			WHERE r.owner_id = ? AND r.thread_id IN (SELECT thread_id FROM candidate_links)
				AND ((length(r.request_key) = 64 AND r.request_key NOT GLOB '*[^0-9a-f]*')
					OR substr(r.request_key, 1, length(?)) = ?)
				AND length(r.request_hash) = 64 AND r.request_hash NOT GLOB '*[^0-9a-f]*'
		), receipt_links AS (
			SELECT r.thread_id, r.request_key, CASE WHEN j.type = 'object' THEN j.value ELSE '{}' END AS result
			FROM receipts r
			JOIN json_each(r.payload, '$.links') j
			WHERE json_type(r.payload, '$.links') = 'array'
				AND json_type(r.payload, '$.revision') = 'integer'
				AND json_extract(r.payload, '$.revision') = r.revision
		)
		SELECT l.id
		FROM receipt_links r
		JOIN candidate_links l ON l.thread_id = r.thread_id AND l.id = json_extract(r.result, '$.id')
		WHERE json_type(r.result, '$.created') = 'true'
			AND (
				(NOT l.has_refs AND length(r.request_key) = 64 AND r.request_key NOT GLOB '*[^0-9a-f]*')
				OR (l.has_refs
					AND NOT EXISTS (SELECT 1 FROM recap_refs c WHERE c.link_id = l.id AND c.event_id IS NULL)
					AND EXISTS (SELECT 1 FROM recap_refs c WHERE c.link_id = l.id
						AND r.request_key = ? || l.thread_id || ':' || c.event_id))
			)
		GROUP BY l.id
		HAVING COUNT(*) = 1 AND MAX(
			json_extract(r.result, '$.from') = l.from_id AND
			json_extract(r.result, '$.to') = l.to_id AND
			json_extract(r.result, '$.rel') = l.rel
		) = 1`, ownerID, string(ids), swarm.DefaultManagerID, ownerID,
		GraphSemanticReceiptPrefix, GraphSemanticReceiptPrefix, GraphSemanticReceiptPrefix).Scan(&matched).Error; err != nil {
		return err
	}
	unverified := make(map[string]bool, len(matched))
	for _, id := range matched {
		unverified[id] = true
	}
	for i := range links {
		links[i].UnverifiedLegacyReplay = unverified[links[i].ID]
	}
	return nil
}
