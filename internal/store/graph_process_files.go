package store

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/write"
	"gorm.io/gorm"
)

// The task binding and original receipts are durable, including after a
// project move or backup restore. Today's files and modification times cannot
// identify what a historical tool observed.
type graphProcessFiles struct {
	tx       *gorm.DB
	bindings map[string]string
	checked  map[[2]string]bool
}

func newGraphProcessFiles(tx *gorm.DB) *graphProcessFiles {
	return &graphProcessFiles{tx: tx, bindings: map[string]string{}, checked: map[[2]string]bool{}}
}

func (p *graphProcessFiles) contains(threadID, file string) (bool, error) {
	if threadID == "" || !graphAbsolutePath(file) {
		return false, nil
	}
	key := [2]string{threadID, file}
	if process, ok := p.checked[key]; ok {
		return process, nil
	}
	binding, ok := p.bindings[threadID]
	if !ok {
		if err := p.tx.Model(&Thread{}).Select("task_workspace").Where("id = ?", threadID).Scan(&binding).Error; err != nil {
			return false, err
		}
		p.bindings[threadID] = binding
	}
	work := graphReceiptWorkDir(binding, threadID, file)
	if work == "" {
		p.checked[key] = false
		return false, nil
	}
	tool, err := p.firstFileTool(threadID, work, file)
	if err != nil {
		return false, err
	}
	process := tool == write.ToolName
	if process {
		taskPath := config.TaskWork + "/" + strings.TrimPrefix(file, work+"/")
		named, err := p.humanNamedFile(threadID, file, taskPath)
		if err != nil {
			return false, err
		}
		process = !named
	}
	p.checked[key] = process
	return process, nil
}

func graphReceiptWorkDir(binding, threadID, file string) string {
	if hasGraphParentSegment(file) {
		return ""
	}
	if bound := graphLocatorPath(binding); graphAbsolutePath(bound) &&
		path.Base(bound) == threadID && path.Base(path.Dir(bound)) == config.TaskDirectory {
		work := bound + "/" + config.TaskWork
		if strings.HasPrefix(file, work+"/") {
			return work
		}
	}
	if config.ManagedTaskPath(binding, threadID) {
		// Managed roots are relative to the original data directory. Match
		// its whole task-specific suffix, including the unique thread ID.
		component := "/" + binding + "/" + config.TaskWork + "/"
		if i := strings.Index(file, component); i >= 0 {
			return file[:i+len(component)-1]
		}
	}
	return ""
}

// The first successful observation matters. A read or edit can establish
// that a file was already material before the agent wrote it. A later read
// of the agent's own output does not establish independent provenance.
func (p *graphProcessFiles) firstFileTool(threadID, work, file string) (string, error) {
	resultText := `CASE WHEN instr(r.text, char(10)) > 0 THEN substr(r.text, 1, instr(r.text,char(10))-1) ELSE r.text END`
	rows, err := p.tx.Raw(`SELECT c.text, `+resultText+`
		FROM events r JOIN events c ON `+graphPairedReceiptCall+`
		WHERE r.thread_id = ? AND r.kind = 'tool_result' AND r.tool_call_id <> ''
			AND COALESCE(r.err,'') = '' AND NOT r.work_record_payload AND NOT c.work_record_payload
			AND substr(c.text, 1, instr(c.text, '(')-1) IN ?
			AND instr(`+resultText+`, ?) > 0
		GROUP BY r.id HAVING COUNT(*) = 1 AND c.seq < r.seq
		AND NOT EXISTS (SELECT 1 FROM events peer
			WHERE peer.thread_id = r.thread_id AND peer.turn_id = r.turn_id AND peer.kind = 'tool_result'
				AND peer.tool_call_id = r.tool_call_id AND peer.id <> r.id AND NOT peer.work_record_payload
				AND COALESCE(peer.agent_id,'') = COALESCE(r.agent_id,'')
				AND COALESCE(peer.worker_generation,0) = COALESCE(r.worker_generation,0)
				AND COALESCE(peer.tool_receipt_scope,'') = COALESCE(r.tool_receipt_scope,''))
		ORDER BY r.seq`, threadID, []string{write.ToolName, read.ToolName, edit.ToolName}, path.Base(file)).Rows()
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var call, result string
		if err := rows.Scan(&call, &result); err != nil {
			return "", err
		}
		tool, _, _ := strings.Cut(call, "(")
		if tool == write.ToolName && graphWrittenPath(result) == file {
			return tool, nil
		}
		locator := parseGraphFileLocator(call, result)
		if locator.absolute == file || (locator.defaultBase && path.Join(work, locator.argument) == file) {
			return tool, nil
		}
	}
	return "", rows.Err()
}

func (p *graphProcessFiles) humanNamedFile(threadID, file, taskPath string) (bool, error) {
	var texts []string
	if err := p.tx.Model(&Event{}).Where(`thread_id = ? AND kind IN ('user_message','steer')
		AND NOT work_record_payload AND instr(replace(text, char(92), '/'), ?) > 0`, threadID, taskPath).
		Pluck("text", &texts).Error; err != nil {
		return false, err
	}
	for _, text := range texts {
		text = strings.ReplaceAll(text, "\\", "/")
		if graphNamesFile(text, file) || graphNamesFile(text, taskPath) {
			return true, nil
		}
	}
	return false, nil
}

func graphNamesFile(text, file string) bool {
	boundary := func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/_-.", r)
	}
	for offset := 0; offset < len(text); {
		i := strings.Index(text[offset:], file)
		if i < 0 {
			break
		}
		start := offset + i
		end := start + len(file)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, size := utf8.DecodeRuneInString(text[end:])
		// A sentence-ending period is a boundary, unlike a file extension.
		following, _ := utf8.DecodeRuneInString(text[end+size:])
		trailingPeriod := after == '.' && (end+size == len(text) || unicode.IsSpace(following))
		if (start == 0 || boundary(before)) && (end == len(text) || trailingPeriod || boundary(after)) {
			return true
		}
		offset = end
	}
	return false
}

// Curation is shared by graph reads, anchor selection, model digests and
// project merge. Retain original rows and never hide an unproven path.
func (c *graphCuration) excludeProcessFiles(tx *gorm.DB, owner string) error {
	var files []GraphSubject
	if err := tx.Select("id", "thread_id", "attrs").Where("owner_id = ? AND kind = 'file' AND turn_id <> ''", owner).Find(&files).Error; err != nil {
		return err
	}
	policy := newGraphProcessFiles(tx)
	for _, subject := range files {
		file, _ := subject.Attrs["path"].(string)
		process, err := policy.contains(subject.ThreadID, file)
		if err != nil {
			return err
		}
		if process {
			c.excluded[subject.ID] = true
		}
	}
	return nil
}

// Use a cited locator to recognize a relative spelling only when the evidence
// relates that spelling to an absolute file. Keep distinct ambiguous identities.
func (w *graphWriter) processFileAttrs(attrs map[string]any) (bool, error) {
	file, _ := attrs["path"].(string)
	if !graphAbsolutePath(file) {
		var resolved string
		for _, evidence := range w.evidence {
			if evidence.Span == nil {
				continue
			}
			locator, err := w.verifiedFileLocator(evidence)
			if err != nil {
				return false, err
			}
			if locator.argument != file || locator.absolute == "" {
				continue
			}
			if resolved != "" && resolved != locator.absolute {
				return false, nil
			}
			resolved = locator.absolute
		}
		file = resolved
	}
	return w.processFiles.contains(w.caller.ThreadID, file)
}

func (w *graphWriter) processSubjectRef(ref string) (bool, error) {
	if ref == "" || w.subjectRefs[ref] != "" {
		return false, nil
	}
	if w.omittedFiles[ref] {
		return true, nil
	}
	var subject GraphSubject
	if err := w.tx.Select("thread_id", "attrs").Where("owner_id = ? AND id = ? AND kind = 'file' AND turn_id <> ''", w.owner(), ref).
		Find(&subject).Error; err != nil {
		return false, err
	}
	file, _ := subject.Attrs["path"].(string)
	return w.processFiles.contains(subject.ThreadID, file)
}

func (w *graphWriter) processFileLink(from, to, id string) (bool, error) {
	if id != "" {
		var link GraphLink
		if err := w.tx.Select("from_id", "to_id").Where("owner_id = ? AND id = ?", w.owner(), id).Find(&link).Error; err != nil {
			return false, err
		}
		from, to = link.FromID, link.ToID
	}
	if process, err := w.processSubjectRef(from); process || err != nil {
		return process, err
	}
	return w.processSubjectRef(to)
}
