package store

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/websearch"
	"github.com/LubyRuffy/eino-tools/write"
	"gorm.io/gorm"
)

// Graph curation preserves old rows and receipts. It excludes only proven
// obsolete generated entries so the graph, model context and project merge
// all use the same findings. A missing receipt never proves exclusion.
type graphCuration struct {
	excluded                map[string]bool
	aliases                 map[string]string
	encoded                 string
	hidden                  string
	excludedLinks           string
	generatedDirectories    map[string]bool
	generatedDirectoryLinks map[string]bool
}

func curateGraph(tx *gorm.DB, owner string) (graphCuration, error) {
	return curateGraphWithHistory(tx, owner, false)
}

func curateGraphWithHistory(tx *gorm.DB, owner string, history bool) (graphCuration, error) {
	var candidates []struct {
		GraphSubject
		ReplayCandidate bool
	}
	const legacyCandidate = `(kind IN ('url','domain','ip','file') AND status = ? AND version = 1
		AND COALESCE(found_by_todo, '') = '' AND EXISTS (
			SELECT 1 FROM turns WHERE turns.id = graph_subjects.turn_id AND turns.thread_id = graph_subjects.thread_id
				AND turns.graph_replay AND turns.graph_replay_mode = 'local'))`
	query := tx.Model(&GraphSubject{}).Where("owner_id = ?", owner)
	if history {
		query = query.Select("id, kind, name, evidence, "+legacyCandidate+" AS replay_candidate", graph.StatusLead).
			Where("kind = 'other' OR "+legacyCandidate, graph.StatusLead)
	} else {
		const isUndoneOrphan = `(hidden_by_correction_undo
			AND NOT EXISTS (SELECT 1 FROM graph_links WHERE graph_links.owner_id = graph_subjects.owner_id
				AND status = ? AND (from_id = graph_subjects.id OR to_id = graph_subjects.id))
			AND NOT EXISTS (SELECT 1 FROM graph_todos WHERE graph_todos.owner_id = graph_subjects.owner_id
				AND status <> ? AND about = graph_subjects.id))`
		query = query.Select("id, kind, name, evidence, "+legacyCandidate+" AS replay_candidate, "+isUndoneOrphan+" AS hidden_by_correction_undo",
			graph.StatusLead, graph.LinkCurrent, graph.TodoSuperseded).
			Where("kind = 'other' OR "+legacyCandidate+" OR hidden_by_correction_undo", graph.StatusLead)
	}
	if err := query.Find(&candidates).Error; err != nil {
		return graphCuration{}, err
	}
	curation := graphCuration{excluded: map[string]bool{}}
	var legacy []GraphSubject
	var undone []string
	for _, subject := range candidates {
		if subject.HiddenByCorrectionUndo {
			undone = append(undone, subject.ID)
		} else if subject.ReplayCandidate {
			legacy = append(legacy, subject.GraphSubject)
		} else if subject.Kind == "other" && graph.ExplanationName(subject.Name) {
			curation.excluded[subject.ID] = true
		}
	}
	if err := curation.excludeReplayNoise(tx, owner, legacy); err != nil {
		return graphCuration{}, err
	}
	if err := curation.excludeProcessFiles(tx, owner); err != nil {
		return graphCuration{}, err
	}
	if err := curation.findIPAliases(tx, owner); err != nil {
		return graphCuration{}, err
	}
	for _, id := range undone {
		curation.excluded[id] = true
	}
	if len(curation.excluded) > 0 {
		ids := make([]string, 0, len(curation.excluded))
		hidden := make([]string, 0, len(curation.excluded))
		for id := range curation.excluded {
			ids = append(ids, id)
			if curation.aliases[id] == "" {
				hidden = append(hidden, id)
			}
		}
		raw, _ := json.Marshal(ids) // A slice of strings always marshals.
		curation.encoded = string(raw)
		if len(hidden) > 0 {
			raw, _ := json.Marshal(hidden)
			curation.hidden = string(raw)
		}
	}
	return curation, nil
}

func (c graphCuration) subjects(query *gorm.DB) *gorm.DB {
	if c.encoded == "" {
		return query
	}
	return query.Where("id NOT IN (SELECT value FROM json_each(?))", c.encoded)
}

func (c graphCuration) links(query *gorm.DB) *gorm.DB {
	if c.excludedLinks == "" {
		return query
	}
	return query.Where("id NOT IN (SELECT value FROM json_each(?))", c.excludedLinks)
}

func (c graphCuration) detachTodos(todos []GraphTodo) {
	for i := range todos {
		todos[i].About = c.canonicalID(todos[i].About)
		if c.excluded[todos[i].About] {
			todos[i].About = ""
		}
	}
}

type graphReplayOrigin struct {
	RequestKey string
	Payload    string
	ThreadID   string
	TurnID     string
	Seq        int64
	Tool       string
}

type graphReplayProvenance struct {
	created bool
	kept    bool
	sources map[graph.Evidence]bool
}

func (c *graphCuration) excludeReplayNoise(tx *gorm.DB, owner string, subjects []GraphSubject) error {
	// Independent directory work can retain both endpoints. Look for
	// mechanically generated links even when neither subject is a candidate.
	var links []GraphLink
	if err := tx.Select("id", "from_id", "to_id", "rel", "status", "version", "attrs", "history", "evidence").
		Where(`owner_id = ? AND rel = 'in_directory' AND COALESCE(found_by_todo, '') = '' AND (
			(status = ? AND version = 1 AND COALESCE(attrs, '{}') IN ('{}', 'null') AND COALESCE(history, '[]') IN ('[]', 'null'))
			OR (status = ? AND version > 1 AND COALESCE(history, '[]') NOT IN ('[]', 'null')))`,
			owner, graph.LinkCurrent, graph.LinkSuperseded).Find(&links).Error; err != nil {
		return err
	}
	if len(subjects)+len(links) == 0 {
		return nil
	}
	pair, join := graphLocalReceiptPrefix+owner+":", graphLocalJoinReceiptPrefix+owner+":"
	var origins []graphReplayOrigin
	// The event ID in a local receipt comes from the original paired result.
	// Match the same identity as replay, including fallback-attempt scope.
	if err := tx.Raw(`SELECT g.request_key, g.payload, r.thread_id, r.turn_id, r.seq,
		(SELECT CASE WHEN COUNT(*) = 1 AND MIN(call.seq) < r.seq THEN MIN(substr(call.text, 1, instr(call.text,'(')-1)) END
		 FROM events call WHERE call.thread_id = r.thread_id AND call.turn_id = r.turn_id
		 AND call.kind = 'tool_call' AND call.tool_call_id = r.tool_call_id
		 AND COALESCE(call.agent_id,'') = COALESCE(r.agent_id,'')
		 AND COALESCE(call.worker_generation,0) = COALESCE(r.worker_generation,0)
		 AND COALESCE(call.tool_receipt_scope,'') = COALESCE(r.tool_receipt_scope,'')
		 AND NOT call.work_record_payload) AS tool
		FROM graph_revisions g
		LEFT JOIN events r ON r.id = CASE
			WHEN substr(g.request_key, 1, length(?)) = ? THEN CAST(substr(g.request_key, length(?)+1) AS INTEGER)
			WHEN substr(g.request_key, 1, length(?)) = ? THEN CAST(substr(g.request_key, length(?)+1) AS INTEGER) END
			AND g.request_key IN (? || r.id, ? || r.id)
			AND r.thread_id = g.owner_id AND r.kind = 'tool_result' AND r.tool_call_id <> ''
			AND COALESCE(r.err, '') = '' AND NOT r.work_record_payload
		WHERE g.owner_id = ?`, pair, pair, pair, join, join, join, pair, join, owner).Scan(&origins).Error; err != nil {
		return err
	}
	bySubjectID := make(map[string]*graphReplayProvenance, len(subjects))
	for _, subject := range subjects {
		bySubjectID[subject.ID] = &graphReplayProvenance{}
	}
	type directoryLink struct {
		from, to string
		evidence []graph.Evidence
		graphReplayProvenance
	}
	byLinkID := make(map[string]*directoryLink, len(links))
	for _, link := range links {
		if evidence, possible := unprovenDirectoryLinkEvidence(link); possible {
			byLinkID[link.ID] = &directoryLink{from: link.FromID, to: link.ToID, evidence: evidence}
		}
	}
	for _, origin := range origins {
		var result graph.Result
		if err := json.Unmarshal([]byte(origin.Payload), &result); err != nil {
			// An unreadable revision cannot establish that noisy replay was the
			// only writer. Keep the older rows available for this owner.
			return nil
		}
		for _, subject := range result.Subjects {
			if row := bySubjectID[subject.ID]; row != nil {
				row.observe(origin, subject.Created, origin.generatedNoise(subject, join))
			}
		}
		for _, link := range result.Links {
			generated := origin.generatedLink(link, result.Subjects, join)
			if link.Status == graph.LinkSuperseded {
				continue
			}
			if row := byLinkID[link.ID]; row != nil {
				row.observe(origin, link.Created, generated && link.Rel == "in_directory" && row.from == link.From && row.to == link.To)
			}
			if generated {
				continue
			}
			for _, id := range []string{link.From, link.To} {
				if row := bySubjectID[id]; row != nil {
					row.kept = true
				}
			}
		}
	}
	var suspect []string
	for _, subject := range subjects {
		if bySubjectID[subject.ID].onlyGeneratedEvidence(subject.Evidence) {
			suspect = append(suspect, subject.ID)
			if subject.Kind == "file" {
				if c.generatedDirectories == nil {
					c.generatedDirectories = make(map[string]bool)
				}
				c.generatedDirectories[subject.ID] = true
			}
		}
	}
	var linkIDs []string
	for id, link := range byLinkID {
		if link.onlyGeneratedEvidence(link.evidence) &&
			!slices.ContainsFunc(link.evidence, func(cite graph.Evidence) bool { return cite.Span != nil }) {
			linkIDs = append(linkIDs, id)
			if c.generatedDirectoryLinks == nil {
				c.generatedDirectoryLinks = make(map[string]bool)
			}
			c.generatedDirectoryLinks[id] = true
		}
	}
	if len(linkIDs) > 0 {
		raw, _ := json.Marshal(linkIDs) // A slice of strings always marshals.
		c.excludedLinks = string(raw)
	}
	return c.excludeUnreferencedNoise(tx, owner, suspect)
}

func (o graphReplayOrigin) generatedNoise(subject graph.SubjectResult, join string) bool {
	switch o.Tool {
	case websearch.ToolName:
		return subject.Kind == "url" || subject.Kind == "domain" || subject.Kind == "ip"
	case read.ToolName, write.ToolName, edit.ToolName:
		return subject.Kind == "file" && (subject.Ref == "directory" ||
			(strings.HasPrefix(o.RequestKey, join) && strings.HasPrefix(subject.Ref, "dir-")))
	default:
		return false
	}
}

func (o graphReplayOrigin) generatedLink(link graph.LinkResult, subjects []graph.SubjectResult, join string) bool {
	if link.Rel == "in_directory" {
		return o.generatedDirectoryLink(link, subjects, join)
	}
	if o.Tool == websearch.ToolName {
		return true
	}
	return o.Tool != "" && strings.HasPrefix(o.RequestKey, join) && link.Rel == "recorded_with"
}

func (o graphReplayOrigin) generatedDirectoryLink(link graph.LinkResult, subjects []graph.SubjectResult, join string) bool {
	switch o.Tool {
	case read.ToolName, write.ToolName, edit.ToolName:
	default:
		return false
	}
	if !strings.HasPrefix(o.RequestKey, join) {
		// The direct file receipt listed the file and its parent in that order.
		return len(subjects) == 2 &&
			subjects[0].Ref == "file" && subjects[0].Kind == "file" && subjects[0].ID == link.From &&
			subjects[1].Ref == "directory" && subjects[1].Kind == "file" && subjects[1].ID == link.To
	}
	// The old completion receipt extended the direct pair with consecutive
	// directory refs. Its separate recorded_with link remains in the task.
	if len(subjects) < 3 || subjects[0].Kind != "file" || subjects[0].Ref != "file" {
		return false
	}
	fromRef := "directory"
	for i := 2; i < len(subjects); i++ {
		from, to := subjects[i-1], subjects[i]
		toRef := "dir-" + strconv.Itoa(i)
		if from.Kind == "file" && from.Ref == fromRef && from.ID == link.From &&
			to.Kind == "file" && to.Ref == toRef && to.ID == link.To {
			return true
		}
		fromRef = toRef
	}
	return false
}

func (s *graphReplayProvenance) observe(origin graphReplayOrigin, created, generated bool) {
	if !generated {
		s.kept = true
		return
	}
	s.created = s.created || created
	if s.sources == nil {
		s.sources = map[graph.Evidence]bool{}
	}
	s.sources[graph.Evidence{ThreadID: origin.ThreadID, TurnID: origin.TurnID, Seq: origin.Seq}] = true
}

func (s graphReplayProvenance) onlyGeneratedEvidence(evidence []graph.Evidence) bool {
	if !s.created || s.kept || len(evidence) == 0 {
		return false
	}
	for _, cite := range evidence {
		if cite.URL != "" || !s.sources[graph.Evidence{ThreadID: cite.ThreadID, TurnID: cite.TurnID, Seq: cite.Seq}] {
			return false
		}
	}
	return true
}

func (c graphCuration) excludeUnreferencedNoise(tx *gorm.DB, owner string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var kept []string
	if err := tx.Raw(`SELECT about FROM graph_todos WHERE owner_id = ? AND about <> ''
		UNION SELECT from_id FROM graph_links WHERE owner_id = ? AND status <> ? AND
			(rel NOT IN ('has_host','in_directory','recorded_with') OR COALESCE(found_by_todo,'') <> '' OR COALESCE(attrs,'{}') NOT IN ('{}','null'))
		UNION SELECT to_id FROM graph_links WHERE owner_id = ? AND status <> ? AND
			(rel NOT IN ('has_host','in_directory','recorded_with') OR COALESCE(found_by_todo,'') <> '' OR COALESCE(attrs,'{}') NOT IN ('{}','null'))`,
		owner, owner, graph.LinkSuperseded, owner, graph.LinkSuperseded).Scan(&kept).Error; err != nil {
		return err
	}
	referenced := make(map[string]bool, len(kept))
	for _, id := range kept {
		referenced[id] = true
	}
	for _, id := range ids {
		if !referenced[id] {
			c.excluded[id] = true
		}
	}
	return nil
}
