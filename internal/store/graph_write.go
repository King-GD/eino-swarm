package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// GraphCaller is the trusted identity of a write. The engine fills it from the
// running turn; nothing in it comes from the model's arguments.
type GraphCaller struct {
	ThreadID   string
	TurnID     string
	AgentID    string
	Generation int
	// CurrentToolCallID and ToolReceiptScope locate this agent's own calls for
	// source_refs or legacy own_tool_call_ids evidence.
	CurrentToolCallID string
	ToolReceiptScope  string
	// ToolEvidenceOnly admits ordinary writes grounded in the caller's own
	// tool results. Explicit extraction supplies its own verified evidence.
	ToolEvidenceOnly bool
	// RequireItemCitations applies to new ordinary tool calls after checking
	// for a durable legacy receipt.
	RequireItemCitations bool
	// CitationSources is a host-owned map of passages offered by semantic
	// replay. Ordinary writes resolve its numeric refs from their own tools.
	CitationSources map[int64]GraphCitationSource
	// SemanticSettlementTurnID is the host-selected round under semantic review.
	// Its verified human events can independently confirm an action outcome.
	SemanticSettlementTurnID string
	// AutomaticLocal is the host's pending projection of this exact finished turn.
	AutomaticLocal bool
	// ReceiptKey and ReceiptHash make a repeated tool call idempotent. Both or
	// neither.
	ReceiptKey  string
	ReceiptHash string
}

// HashGraphBatch binds a tool-call receipt to the exact body of the batch.
func HashGraphBatch(batch graph.Batch) (string, error) {
	raw, err := json.Marshal(batch)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ApplyGraph commits one batch in a single transaction. The result says
// whether it was replayed from an earlier identical call, in which case
// nothing was written. A refusal leaves the graph exactly as it was.
func (s *Store) ApplyGraph(ctx context.Context, caller GraphCaller, batch graph.Batch) (graph.Result, bool, error) {
	if err := ctx.Err(); err != nil {
		return graph.Result{}, false, err
	}
	if err := batch.Valid(); err != nil {
		return graph.Result{}, false, err
	}
	if (caller.ReceiptKey == "") != (caller.ReceiptHash == "") {
		return graph.Result{}, false, fmt.Errorf("%w: a write receipt needs both key and hash", graph.ErrInvalid)
	}
	cat, err := graph.Default()
	if err != nil {
		return graph.Result{}, false, err
	}
	var (
		result   graph.Result
		replayed bool
	)
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, replayed, err = applyGraph(tx, cat, caller, batch)
		return err
	})
	if err != nil {
		return graph.Result{}, false, fmt.Errorf("store: write graph: %w", err)
	}
	return result, replayed, nil
}

// errGraphProbe rolls a validation transaction back after the batch was accepted.
var errGraphProbe = errors.New("graph probe")

// ProbeGraph runs the write and rolls it back. A nil error means the batch would
// commit; the database is unchanged either way. The official write is ApplyGraph.
func (s *Store) ProbeGraph(ctx context.Context, caller GraphCaller, batch graph.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := batch.Valid(); err != nil {
		return err
	}
	if (caller.ReceiptKey == "") != (caller.ReceiptHash == "") {
		return fmt.Errorf("%w: a write receipt needs both key and hash", graph.ErrInvalid)
	}
	cat, err := graph.Default()
	if err != nil {
		return err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, _, err := applyGraph(tx, cat, caller, batch); err != nil {
			return err
		}
		return errGraphProbe
	})
	if errors.Is(err, errGraphProbe) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: write graph: %w", err)
	}
	return nil
}

func applyGraph(tx *gorm.DB, cat *graph.Catalog, caller GraphCaller, batch graph.Batch) (graph.Result, bool, error) {
	if err := graphOwnerCheck(tx, caller); err != nil {
		return graph.Result{}, false, err
	}
	if caller.ReceiptKey != "" {
		frozen, found, err := replayGraphReceipt(tx, caller)
		if err != nil {
			return graph.Result{}, false, err
		}
		if found {
			return frozen, true, nil
		}
	}
	strict := batch.UsesCitations()
	if caller.RequireItemCitations && !strict {
		return graph.Result{}, false, fmt.Errorf("%w: use item citations from read_graph sources", graph.ErrInvalid)
	}
	var evidence []graph.Evidence
	if !strict {
		var err error
		evidence, err = resolveGraphEvidence(tx, caller, batch)
		if err != nil {
			return graph.Result{}, false, err
		}
	}
	w := &graphWriter{tx: tx, cat: cat, ownerID: caller.ThreadID, caller: caller, evidence: evidence, now: time.Now().UTC(),
		strictEvidence: strict, subjectRefs: map[string]string{}, todoRefs: map[string]string{},
		processFiles: newGraphProcessFiles(tx), omittedFiles: map[string]bool{}}
	if err := w.apply(batch); err != nil {
		return graph.Result{}, false, err
	}
	result := w.result
	if err := w.commit(&result); err != nil {
		return graph.Result{}, false, err
	}
	return result, false, nil
}

// graphOwnerCheck requires a live task and its own non-planning, non-cancelled turn.
func graphOwnerCheck(tx *gorm.DB, caller GraphCaller) error {
	var thread Thread
	if err := tx.Select("id", "plan_mode").Take(&thread, "id = ?", caller.ThreadID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: the conversation no longer exists", graph.ErrInvalid)
		}
		return err
	}
	var turn Turn
	if err := tx.Select("id", "thread_id", "status", "work_ledger", "work_ledger_read_only", "graph_replay", "graph_local_pending").
		Take(&turn, "id = ?", caller.TurnID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: the turn no longer exists", graph.ErrInvalid)
		}
		return err
	}
	if turn.ThreadID != thread.ID || turn.Status == TurnCancelled {
		return fmt.Errorf("%w: the turn has another owner or was cancelled", graph.ErrInvalid)
	}
	if caller.AutomaticLocal && (!turn.GraphLocalPending || !turn.GraphTools || turn.GraphReplay || turn.Status != TurnDone || thread.PlanMode || turn.GraphReadOnly) {
		return ErrGraphLocalProjectionClosed
	}
	if thread.PlanMode || turn.GraphReadOnly {
		return fmt.Errorf("%w: planning can read the graph but cannot write it", graph.ErrInvalid)
	}
	return nil
}

func replayGraphReceipt(tx *gorm.DB, caller GraphCaller) (graph.Result, bool, error) {
	var row GraphRevision
	err := tx.Take(&row, "request_key = ?", caller.ReceiptKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return graph.Result{}, false, nil
	}
	if err != nil {
		return graph.Result{}, false, err
	}
	if row.OwnerID != caller.ThreadID {
		return graph.Result{}, false, fmt.Errorf("%w: this tool call was already recorded in another graph", graph.ErrConflict)
	}
	if row.RequestHash != caller.ReceiptHash {
		return graph.Result{}, false, fmt.Errorf("%w: this tool call id was already used with a different body", graph.ErrConflict)
	}
	var frozen graph.Result
	if err := json.Unmarshal([]byte(row.Payload), &frozen); err != nil {
		return graph.Result{}, false, fmt.Errorf("store: invalid graph receipt: %w", err)
	}
	return frozen, true, nil
}

type graphWriter struct {
	tx                  *gorm.DB
	cat                 *graph.Catalog
	ownerID             string
	caller              GraphCaller
	evidence            []graph.Evidence
	strictEvidence      bool
	settlementSource    bool
	citationCache       map[int64]verifiedGraphSource
	fileLocatorCache    map[int64]graphFileLocator
	processFiles        *graphProcessFiles
	omittedFiles        map[string]bool
	directoryCuration   *graphCuration
	observedDirectories map[string]bool
	now                 time.Time
	result              graph.Result

	subjectRefs map[string]string
	todoRefs    map[string]string

	createdSubjects []string
	createdLinks    []string
	settled         []string

	order     []string // todo ids in list order, loaded on first use
	stored    map[string]int
	orderLoad bool
	todoIdx   map[string]int // result index by todo id
}

func (w *graphWriter) owner() string { return w.ownerID }

func (w *graphWriter) apply(batch graph.Batch) error {
	for i, in := range batch.Subjects {
		citations, err := w.selectItemEvidence(in.Citations)
		if err != nil {
			return w.itemCitationError(batch, "subjects", i, err)
		}
		in.Citations = citations
		res, err := w.subject(graph.ClassifyRepositorySubject(in))
		if err != nil {
			return fmt.Errorf("subjects[%d]: %w", i, err)
		}
		if res.ID != "" {
			w.result.Subjects = append(w.result.Subjects, res)
		}
	}
	w.todoIdx = map[string]int{}
	for i, in := range batch.Todos {
		process, err := w.processSubjectRef(in.About)
		if err != nil {
			return fmt.Errorf("todos[%d]: %w", i, err)
		}
		if process {
			in.About = ""
		}
		citations, err := w.selectItemEvidence(in.Citations)
		if err != nil {
			return w.itemCitationError(batch, "todos", i, err)
		}
		in.Citations = citations
		res, err := w.todo(in)
		if err != nil {
			return fmt.Errorf("todos[%d]: %w", i, err)
		}
		w.todoIdx[res.ID] = len(w.result.Todos)
		w.result.Todos = append(w.result.Todos, res)
	}
	for i, in := range batch.Links {
		process, err := w.processFileLink(in.From, in.To, in.ID)
		if err != nil {
			return fmt.Errorf("links[%d]: %w", i, err)
		}
		if process {
			continue
		}
		citations, err := w.selectItemEvidence(in.Citations)
		if err != nil {
			return w.itemCitationError(batch, "links", i, err)
		}
		in.Citations = citations
		res, err := w.link(in)
		if err != nil {
			return fmt.Errorf("links[%d]: %w", i, err)
		}
		w.result.Links = append(w.result.Links, res)
	}
	for i, in := range batch.LinkEdits {
		process, err := w.processFileLink("", "", in.ID)
		if err != nil {
			return fmt.Errorf("link_edits[%d]: %w", i, err)
		}
		if process {
			continue
		}
		citations, err := w.selectItemEvidence(in.Citations)
		if err != nil {
			return w.itemCitationError(batch, "link_edits", i, err)
		}
		res, err := w.reviseLink(graph.LinkInput{ID: in.ID, Version: in.Version, Status: in.Status, Attrs: in.Attrs, Citations: citations})
		if err != nil {
			return fmt.Errorf("link_edits[%d]: %w", i, err)
		}
		w.result.Links = append(w.result.Links, res)
	}
	return w.newSubjectsAreLinked()
}

// newSubjectsAreLinked refuses a subject that this batch created and did not
// attach to anything. A node is one end of a link. The single subject of an
// empty graph is the exception, because there is nothing else to connect.
func (w *graphWriter) newSubjectsAreLinked() error {
	// An exact observation can stand alone. The canvas supplies scope links;
	// requiring a semantic edge here would invite a made-up relationship.
	if len(w.createdSubjects) == 0 || w.strictEvidence {
		return nil
	}
	linked := map[string]struct{}{}
	for _, link := range w.result.Links {
		if link.Status == graph.LinkSuperseded {
			continue
		}
		linked[link.From] = struct{}{}
		linked[link.To] = struct{}{}
	}
	var alone []string
	for _, id := range w.createdSubjects {
		if _, ok := linked[id]; !ok {
			alone = append(alone, id)
		}
	}
	if len(alone) == 0 {
		return nil
	}
	if len(alone) == 1 && len(w.createdSubjects) == 1 {
		curation, err := curateGraph(w.tx, w.owner())
		if err != nil {
			return err
		}
		var others int64
		if err := curation.subjects(w.tx.Model(&GraphSubject{}).Where("owner_id = ? AND id <> ?", w.owner(), alone[0])).Count(&others).Error; err != nil {
			return err
		}
		if others == 0 {
			return nil
		}
	}
	return fmt.Errorf("%w: a new subject needs a link to another subject. Use its ref in links[].from or links[].to in the same call", graph.ErrInvalid)
}

// commit stamps the settlement, saves the list order and the revision.
func (w *graphWriter) commit(result *graph.Result) error {
	if len(w.settled) == 1 {
		// One settlement in the batch owns what the batch found. With several
		// the attribution would be a guess, so none is made.
		for _, set := range []struct {
			table string
			ids   []string
		}{{"graph_subjects", w.createdSubjects}, {"graph_links", w.createdLinks}} {
			if len(set.ids) == 0 {
				continue
			}
			if err := w.tx.Table(set.table).Where("id IN ?", set.ids).Update("found_by_todo", w.settled[0]).Error; err != nil {
				return err
			}
		}
	}
	if err := w.savePositions(result); err != nil {
		return err
	}
	last, err := graphRevision(w.tx, w.owner())
	if err != nil {
		return err
	}
	result.Revision = last + 1
	payload, err := json.Marshal(result)
	if err != nil {
		return err
	}
	row := GraphRevision{OwnerID: w.owner(), Revision: result.Revision, Payload: string(payload), ThreadID: w.caller.ThreadID, CreatedAt: w.now}
	if w.caller.ReceiptKey != "" {
		key := w.caller.ReceiptKey
		row.RequestKey, row.RequestHash = &key, w.caller.ReceiptHash
	}
	return w.tx.Create(&row).Error
}

// ---------- subjects ----------

func (w *graphWriter) subject(in graph.SubjectInput) (graph.SubjectResult, error) {
	if in.Ref != "" {
		if _, dup := w.subjectRefs[in.Ref]; dup || w.omittedFiles[in.Ref] {
			return graph.SubjectResult{}, fmt.Errorf("%w: ref %q is used twice in one call", graph.ErrInvalid, in.Ref)
		}
	}
	if in.Status != "" && !slices.Contains([]string{graph.StatusLead, graph.StatusConfirmed, graph.StatusRetracted}, in.Status) {
		return graph.SubjectResult{}, fmt.Errorf("%w: subject status must be lead, confirmed or retracted", graph.ErrInvalid)
	}
	var (
		current *GraphSubject
		byID    = in.ID != ""
	)
	if byID {
		var row GraphSubject
		if err := w.tx.Take(&row, "id = ? AND owner_id = ?", in.ID, w.owner()).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return graph.SubjectResult{}, fmt.Errorf("%w: subject %s does not exist here", graph.ErrInvalid, in.ID)
			}
			return graph.SubjectResult{}, err
		}
		current = &row
		if in.Kind != "" && in.Kind != row.Kind {
			return graph.SubjectResult{}, fmt.Errorf("%w: a subject cannot change kind", graph.ErrInvalid)
		}
	} else if in.Version != 0 {
		return graph.SubjectResult{}, fmt.Errorf("%w: version needs the subject id", graph.ErrInvalid)
	}
	kindID := in.Kind
	if current != nil {
		kindID = current.Kind
	}
	kind := w.cat.Kind(kindID)
	if kind == nil {
		return graph.SubjectResult{}, fmt.Errorf("%w: unknown kind %q; use one of %s", graph.ErrInvalid, kindID, strings.Join(w.cat.IDs(), ", "))
	}
	attrs := in.Attrs
	if current == nil && w.strictEvidence && kind.ID == "file" {
		var err error
		attrs, err = w.strictFileAttrs(attrs)
		if err != nil {
			return graph.SubjectResult{}, err
		}
	}
	attrs, err := kind.Clean(attrs)
	if err != nil {
		return graph.SubjectResult{}, err
	}
	if current == nil {
		if w.processFiles != nil && kind.ID == "file" {
			process, err := w.processFileAttrs(attrs)
			if err != nil || process {
				w.omittedFiles[in.Ref] = process
				return graph.SubjectResult{}, err
			}
		}
		keys, err := kind.IdentityKeys(attrs)
		if err != nil {
			return graph.SubjectResult{}, err
		}
		matches, err := w.matchKeys(kind.ID, keys)
		if err != nil {
			return graph.SubjectResult{}, err
		}
		switch len(matches) {
		case 0:
			return w.createSubject(in, kind, attrs, keys)
		case 1:
			var row GraphSubject
			if err := w.tx.Take(&row, "id = ?", matches[0]).Error; err != nil {
				return graph.SubjectResult{}, err
			}
			current = &row
		default:
			return graph.SubjectResult{}, &graph.AmbiguousError{IDs: matches}
		}
	}
	if w.processFiles != nil && byID {
		process, err := w.processSubjectRef(in.ID)
		if err != nil || process {
			w.omittedFiles[in.Ref], w.omittedFiles[in.ID] = process, process
			return graph.SubjectResult{}, err
		}
	}
	if err := w.requireDirectorySubjectObservation(current, in.Citations); err != nil {
		return graph.SubjectResult{}, err
	}
	return w.updateSubject(in, kind, current, attrs, byID)
}

// matchKeys returns the distinct subjects holding any of the keys.
func (w *graphWriter) matchKeys(kind string, keys []graph.KeyValue) ([]string, error) {
	var ids []string
	for _, key := range keys {
		var found []string
		if err := graphSubjectKeyMatch(w.tx, w.owner(), kind, key.Name, key.Value).
			Pluck("subject_id", &found).Error; err != nil {
			return nil, err
		}
		for _, id := range found {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func graphSubjectKeyMatch(tx *gorm.DB, owner, kind, name, value string) *gorm.DB {
	query := tx.Model(&GraphSubjectKey{}).Where("owner_id = ? AND kind = ? AND key_name = ?", owner, kind, name)
	if kind == "repo" && name == "url" {
		if _, ok := graph.CanonicalGitHubRepositoryKey(value); ok {
			// SQLite's built-in ASCII fold matches the GitHub locator grammar.
			// Old rows stay intact, and competing rows still report ambiguity.
			return query.Where("value = ? COLLATE NOCASE", value)
		}
	}
	return query.Where("value = ?", value)
}

func (w *graphWriter) requireEvidence(status string) error {
	if status == graph.StatusConfirmed && len(w.evidence) == 0 {
		return fmt.Errorf("%w: a confirmed subject needs evidence: cite events with evidence or own_tool_call_ids", graph.ErrInvalid)
	}
	if status == graph.StatusConfirmed && w.strictEvidence && !w.settlementSource {
		return fmt.Errorf("%w: confirmation needs a substantive verified tool result", graph.ErrInvalid)
	}
	return nil
}

func (w *graphWriter) createSubject(in graph.SubjectInput, kind *graph.Kind, attrs map[string]any, keys []graph.KeyValue) (graph.SubjectResult, error) {
	if w.strictEvidence && kind.ID == "file" {
		name, _ := attrs["path"].(string)
		parent, err := w.citesDescendantFileLocator(name)
		if err != nil {
			return graph.SubjectResult{}, err
		}
		if parent && !w.citesExactDirectory(name, in.Citations) {
			return graph.SubjectResult{}, errGraphUnobservedDirectory
		}
	}
	status := in.Status
	if status == "" {
		status = graph.StatusLead
	}
	if w.strictEvidence && status == graph.StatusRetracted {
		return graph.SubjectResult{}, fmt.Errorf("%w: retract a recorded subject by id and version", graph.ErrInvalid)
	}
	if err := w.requireEvidence(status); err != nil {
		return graph.SubjectResult{}, err
	}
	row := GraphSubject{
		ID: NewID("sj_"), OwnerID: w.owner(), Kind: kind.ID, Name: kind.DisplayName(attrs), Attrs: attrs,
		Status: status, Evidence: unionEvidence(nil, w.evidence), Version: 1,
		ThreadID: w.caller.ThreadID, TurnID: w.caller.TurnID, AgentID: w.caller.AgentID, Generation: w.caller.Generation,
		UpdatedThreadID: w.caller.ThreadID, UpdatedTurnID: w.caller.TurnID, UpdatedBy: w.caller.AgentID, UpdatedGeneration: w.caller.Generation,
		CreatedAt: w.now, UpdatedAt: w.now,
	}
	if err := w.tx.Create(&row).Error; err != nil {
		return graph.SubjectResult{}, err
	}
	if err := w.insertKeys(row, keys); err != nil {
		return graph.SubjectResult{}, err
	}
	w.createdSubjects = append(w.createdSubjects, row.ID)
	w.noteSubjectRef(in.Ref, row.ID)
	return graph.SubjectResult{Ref: in.Ref, ID: row.ID, Kind: row.Kind, Name: row.Name, Version: row.Version, Created: true}, nil
}

func (w *graphWriter) noteSubjectRef(ref, id string) {
	if ref != "" {
		w.subjectRefs[ref] = id
	}
}

func (w *graphWriter) insertKeys(row GraphSubject, keys []graph.KeyValue) error {
	for _, key := range keys {
		rec := GraphSubjectKey{OwnerID: row.OwnerID, Kind: row.Kind, KeyName: key.Name, Value: key.Value, SubjectID: row.ID}
		var holder string
		err := w.tx.Model(&GraphSubjectKey{}).Select("subject_id").
			Where("owner_id = ? AND kind = ? AND key_name = ? AND value = ?", rec.OwnerID, rec.Kind, rec.KeyName, rec.Value).
			Limit(1).Scan(&holder).Error
		if err != nil {
			return err
		}
		if holder != "" && holder != row.ID {
			return &graph.AmbiguousError{IDs: []string{row.ID, holder}}
		}
		if holder == "" {
			if err := w.tx.Create(&rec).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *graphWriter) updateSubject(in graph.SubjectInput, kind *graph.Kind, current *GraphSubject, attrs map[string]any, byID bool) (graph.SubjectResult, error) {
	res := graph.SubjectResult{Ref: in.Ref, ID: current.ID, Kind: current.Kind}
	if in.Version != 0 && in.Version != current.Version {
		return res, fmt.Errorf("%w: subject %s is at version %d, not %d; read it again", graph.ErrConflict, current.ID, current.Version, in.Version)
	}
	versioned := in.Version != 0
	stored := kind.Normalized(current.Attrs)
	var next map[string]any
	if versioned {
		next = kind.Overwrite(stored, attrs)
	} else {
		var conflicts []string
		next, conflicts = kind.MergeAdditive(stored, attrs)
		for _, name := range conflicts {
			res.Ignored = append(res.Ignored, name)
		}
	}
	status := current.Status
	// The engine sets HostRetract after reading this lead. An ordinary status
	// change still needs the current version, and this one must not turn an
	// additive attribute merge into an overwrite.
	if in.HostRetract && current.Status == graph.StatusLead && !w.strictEvidence {
		status = graph.StatusRetracted
	} else if in.Status != "" && in.Status != current.Status {
		switch {
		case versioned:
			status = in.Status
		case byID:
			return res, fmt.Errorf("%w: changing a subject's status needs its current version", graph.ErrInvalid)
		default:
			res.Ignored = append(res.Ignored, "status")
		}
	}
	if status != current.Status {
		if err := w.requireEvidence(status); err != nil {
			return res, err
		}
	}
	var storedKeys []graph.KeyValue
	var keyRows []GraphSubjectKey
	if err := w.tx.Where("subject_id = ?", current.ID).Find(&keyRows).Error; err != nil {
		return res, err
	}
	for _, k := range keyRows {
		storedKeys = append(storedKeys, graph.KeyValue{Name: k.KeyName, Value: k.Value})
	}
	nextKeys, err := kind.IdentityKeys(next)
	if err != nil {
		return res, err
	}
	if err := kind.CheckKeyTransition(storedKeys, nextKeys); err != nil {
		return res, err
	}
	changed := !sameAttrs(stored, next) || status != current.Status
	if w.strictEvidence && versioned && changed {
		if err := w.requireNewerEvidence(current.Evidence); err != nil {
			return res, err
		}
	}
	evidence := unionEvidence(current.Evidence, w.evidence)
	if !changed && sameGraphEvidence(evidence, current.Evidence) {
		res.Name, res.Version = current.Name, current.Version
		w.noteSubjectRef(in.Ref, current.ID)
		return res, nil
	}
	update := map[string]any{"evidence": evidenceJSON(evidence)}
	if current.HiddenByCorrectionUndo {
		update["hidden_by_correction_undo"] = false
	}
	version := current.Version
	if changed {
		version++
		update["attrs"] = attrsJSON(next)
		update["name"] = kind.DisplayName(next)
		update["status"] = status
		update["version"] = version
		update["updated_at"] = w.now
		update["updated_thread_id"], update["updated_turn_id"] = w.caller.ThreadID, w.caller.TurnID
		update["updated_by"], update["updated_generation"] = w.caller.AgentID, w.caller.Generation
	}
	if err := w.tx.Model(&GraphSubject{}).Where("id = ? AND version = ?", current.ID, current.Version).UpdateColumns(update).Error; err != nil {
		return res, err
	}
	if changed {
		// Keys that were superseded go; new ones are added.
		for _, k := range keyRows {
			if !slices.Contains(nextKeys, graph.KeyValue{Name: k.KeyName, Value: k.Value}) {
				if err := w.tx.Delete(&GraphSubjectKey{}, k.ID).Error; err != nil {
					return res, err
				}
			}
		}
		if err := w.insertKeys(GraphSubject{ID: current.ID, OwnerID: current.OwnerID, Kind: current.Kind}, nextKeys); err != nil {
			return res, err
		}
	}
	res.Name, res.Version = kind.DisplayName(next), version
	w.noteSubjectRef(in.Ref, current.ID)
	return res, nil
}

func sameAttrs(a, b map[string]any) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return string(ra) == string(rb)
}

// UpdateColumns with a map bypasses gorm's JSON serializer, so these columns
// are encoded here exactly as the serializer would write them.
func evidenceJSON(ev []graph.Evidence) string {
	if ev == nil {
		ev = []graph.Evidence{}
	}
	raw, _ := json.Marshal(ev)
	return string(raw)
}

func attrsJSON(attrs map[string]any) string {
	raw, _ := json.Marshal(attrs)
	return string(raw)
}

// ---------- links ----------

func (w *graphWriter) resolveSubject(ref string) (string, error) {
	if id, ok := w.subjectRefs[ref]; ok {
		return id, nil
	}
	var subject GraphSubject
	if ref != "" {
		if err := w.tx.Select("id", "thread_id", "turn_id", "kind", "status", "version", "found_by_todo").
			Where("id = ? AND owner_id = ?", ref, w.owner()).Limit(1).Find(&subject).Error; err != nil {
			return "", err
		}
	}
	if subject.ID == "" {
		return "", fmt.Errorf("%w: %q is neither a subject id nor a ref of this call", graph.ErrInvalid, ref)
	}
	if err := w.requireDirectorySubjectObservation(&subject, nil); err != nil {
		return "", err
	}
	return subject.ID, nil
}

func (w *graphWriter) link(in graph.LinkInput) (graph.LinkResult, error) {
	if in.ID != "" {
		return w.reviseLink(in)
	}
	if in.Version != 0 || (in.Status != "" && in.Status != graph.LinkCurrent) {
		return graph.LinkResult{}, fmt.Errorf("%w: changing a link needs its id and version", graph.ErrInvalid)
	}
	rel := strings.TrimSpace(in.Rel)
	if rel == "" || utf8.RuneCountInString(rel) > graph.MaxRel {
		return graph.LinkResult{}, fmt.Errorf("%w: rel is 1 to %d characters", graph.ErrInvalid, graph.MaxRel)
	}
	attrs, err := graph.CleanLinkAttrs(in.Attrs)
	if err != nil {
		return graph.LinkResult{}, err
	}
	from, err := w.resolveSubject(in.From)
	if err != nil {
		return graph.LinkResult{}, err
	}
	to, err := w.resolveSubject(in.To)
	if err != nil {
		return graph.LinkResult{}, err
	}
	return w.writeLink(from, to, rel, attrs, in.Citations)
}

func (w *graphWriter) writeLink(from, to, rel string, attrs map[string]any, citations []graph.Citation) (graph.LinkResult, error) {
	if from == to {
		return graph.LinkResult{}, fmt.Errorf("%w: a link needs two different subjects", graph.ErrInvalid)
	}
	var row GraphLink
	err := w.tx.Take(&row, "owner_id = ? AND from_id = ? AND to_id = ? AND rel = ?", w.owner(), from, to, rel).Error
	if err == nil {
		if w.strictEvidence && row.Status == graph.LinkSuperseded {
			return graph.LinkResult{}, fmt.Errorf("%w: this link was superseded; revise it explicitly by id and version", graph.ErrConflict)
		}
		if err := w.requireDirectoryLinkObservation(row, citations); err != nil {
			return graph.LinkResult{}, err
		}
		merged := map[string]any{}
		for k, v := range row.Attrs {
			merged[k] = v
		}
		for k, v := range attrs {
			if _, has := merged[k]; !has {
				merged[k] = v
			} else if w.strictEvidence && !sameAttrs(map[string]any{k: merged[k]}, map[string]any{k: v}) {
				return graph.LinkResult{}, fmt.Errorf("%w: revising a current link attribute needs its id and version", graph.ErrConflict)
			}
		}
		if w.strictEvidence {
			if _, err := graph.CleanLinkAttrs(merged); err != nil {
				return graph.LinkResult{}, err
			}
		}
		if row.HumanRecorded && !w.hasNewerEvidence(row.HumanThroughSeq) {
			return w.linkResult(row, false), nil
		}
		evidence := unionEvidence(row.Evidence, w.evidence)
		if !sameAttrs(row.Attrs, merged) || !sameGraphEvidence(evidence, row.Evidence) {
			if err := w.tx.Model(&GraphLink{}).Where("id = ?", row.ID).
				UpdateColumns(map[string]any{"attrs": attrsJSON(merged), "evidence": evidenceJSON(evidence)}).Error; err != nil {
				return graph.LinkResult{}, err
			}
		}
		return w.linkResult(row, false), nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return graph.LinkResult{}, err
	}
	row = GraphLink{ID: NewID("lk_"), OwnerID: w.owner(), FromID: from, ToID: to, Rel: rel, Attrs: attrs,
		Version: 1, Status: graph.LinkCurrent,
		Evidence: unionEvidence(nil, w.evidence), ThreadID: w.caller.ThreadID, TurnID: w.caller.TurnID,
		AgentID: w.caller.AgentID, Generation: w.caller.Generation, CreatedAt: w.now}
	if err := w.tx.Create(&row).Error; err != nil {
		return graph.LinkResult{}, err
	}
	w.createdLinks = append(w.createdLinks, row.ID)
	return w.linkResult(row, true), nil
}
