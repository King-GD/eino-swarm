package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/webfetch"
	"github.com/LubyRuffy/eino-tools/write"
)

// replayRecordedWith joins separate tool receipts in one task. It records that
// both subjects were kept for this task, not that one led to the other.
const replayRecordedWith = "recorded_with"

func (rt *runtime) replayGraphLocally(ctx context.Context, turn *store.Turn) (string, error) {
	e := rt.engine
	if err := e.clearGraphForReplay(ctx, turn); err != nil {
		return "", err
	}
	// Resume from the committed join so a partially written pair cannot
	// move the hub away from sources that have already been connected.
	anchor, err := e.store.GraphReplayAnchor(ctx, turn.ThreadID, replayRecordedWith)
	if err != nil {
		return "", err
	}
	return rt.replayLocalReceipts(ctx, turn, anchor)
}

var graphLocalTools = []string{webfetch.ToolName, read.ToolName, write.ToolName, edit.ToolName}

func (rt *runtime) replayLocalReceipts(ctx context.Context, turn *store.Turn, anchor string) (string, error) {
	e := rt.engine
	const pageSize = 32
	var cursor store.GraphReplayReceipt
	writes := 0
	caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID}
	for {
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		receipts, err := e.store.GraphReplayReceipts(ctx, turn, cursor, graphLocalTools, pageSize)
		if err != nil {
			return "", err
		}
		for _, receipt := range receipts {
			var written int
			anchor, written, err = e.applyLocalGraphReceipt(ctx, caller, anchor, receipt)
			if err != nil {
				return "", err
			}
			writes += written
		}
		if len(receipts) < pageSize {
			break
		}
		last := receipts[len(receipts)-1]
		cursor.TurnSeq, cursor.Seq = last.TurnSeq, last.Seq
	}
	if err := context.Cause(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("Recorded %d new evidence batches.", writes), nil
}

func (e *Engine) applyLocalGraphReceipt(ctx context.Context, caller store.GraphCaller, anchor string, receipt store.GraphReplayReceipt) (string, int, error) {
	if caller.AutomaticLocal && !store.GraphSemanticSubstantiveToolText(receipt.Text) {
		return anchor, 0, nil
	}
	base := localGraphBatch(receipt)
	if base.Empty() {
		return anchor, 0, nil
	}
	writes := 0
	commit := func(key string, batch graph.Batch) (graph.Result, error) {
		caller.ReceiptKey = key
		batch.Evidence = []graph.Evidence{{ThreadID: caller.ThreadID, TurnID: receipt.TurnID, Seq: receipt.Seq}}
		result, changed, err := e.applyReplayBatch(ctx, caller, batch)
		if changed {
			writes++
		}
		if err == nil && anchor == "" && len(result.Subjects) != 0 {
			anchor, err = e.store.EarliestGraphSubjectID(ctx, caller.ThreadID)
		}
		return result, err
	}
	fileOnly := base.Subjects[0].Kind == "file"
	if !fileOnly {
		result, err := commit(receipt.Key(caller.ThreadID), base)
		if err != nil {
			return anchor, writes, err
		}
		// A completed old direct receipt pins its prior identity. Completing its
		// optional join must not create a newly classified repository for it.
		for i, subject := range base.Subjects {
			classified := graph.ClassifyRepositorySubject(subject)
			if classified.Kind == subject.Kind {
				continue
			}
			if i >= len(result.Subjects) || result.Subjects[i].Ref != subject.Ref || result.Subjects[i].ID == "" {
				return anchor, writes, fmt.Errorf("%w: saved local receipt has no matching subject identity", graph.ErrInvalid)
			}
			if stored := result.Subjects[i]; stored.Kind == subject.Kind {
				base.Subjects[i] = graph.SubjectInput{Ref: subject.Ref, ID: stored.ID}
			}
		}
	}
	join, err := e.localJoinBatch(ctx, caller.ThreadID, base, anchor)
	if err != nil {
		return anchor, writes, err
	}
	// File-only replay uses the completion receipt once. A legacy
	// direct pair can retain its exact body and original receipt.
	if fileOnly && join.Empty() {
		join = base
	}
	if !join.Empty() {
		_, err = commit(receipt.JoinKey(caller.ThreadID), join)
	}
	return anchor, writes, err
}

func (e *Engine) applyReplayBatch(ctx context.Context, caller store.GraphCaller, batch graph.Batch) (graph.Result, bool, error) {
	hash, err := store.HashGraphBatch(batch)
	if err != nil {
		return graph.Result{}, false, err
	}
	caller.ReceiptHash = hash
	lock := e.lockGraphWrite
	if caller.AutomaticLocal {
		lock = e.lockGraphLocalWrite
	}
	unlock, err := lock(ctx, caller.TurnID)
	if err != nil {
		return graph.Result{}, false, err
	}
	defer unlock()
	result, replayed, err := e.store.ApplyGraph(ctx, caller, batch)
	return result, err == nil && !replayed && len(result.Subjects)+len(result.Links)+len(result.Todos) > 0, err
}

// The relation is a property of the fetched URL. Search hits remain in the
// original tool result until another source selects or corroborates them.
func localGraphBatch(receipt store.GraphReplayReceipt) graph.Batch {
	if file := replayReceiptFile(receipt); file != "" {
		return fileGraphBatch(file)
	}
	address := replayFetchedURL(receipt)
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || len(address) > graph.MaxEvidenceURL ||
		(!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return graph.Batch{}
	}
	canonical, err := graph.NormalizeURL(address)
	if err != nil {
		return graph.Batch{}
	}
	kind := "domain"
	host, err := graph.NormalizeDomain(u.Hostname())
	if err != nil {
		kind = "ip"
		host, err = graph.NormalizeIP(u.Hostname())
		if err != nil {
			return graph.Batch{}
		}
	}
	// Preserve the original refs and order so committed direct pairs replay
	// with the same body hash.
	return graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "subject-1", Kind: "url", Attrs: map[string]any{"url": canonical}},
			{Ref: "subject-2", Kind: kind, Attrs: map[string]any{kind: host}},
		},
		Links: []graph.LinkInput{{From: "subject-1", To: "subject-2", Rel: "has_host"}},
	}
}

func replayFetchedURL(receipt store.GraphReplayReceipt) string {
	result := strings.TrimSpace(receipt.Text)
	if toolCallName(receipt.CallText) != webfetch.ToolName || result == "" || strings.HasPrefix(strings.ToLower(result), "error:") {
		return ""
	}
	_, args, ok := strings.Cut(receipt.CallText, "(")
	var target struct{ URL string }
	if ok && strings.HasSuffix(args, ")") && json.Unmarshal([]byte(strings.TrimSuffix(args, ")")), &target) == nil {
		return target.URL
	}
	return ""
}

func (e *Engine) localJoinBatch(ctx context.Context, owner string, batch graph.Batch, anchor string) (graph.Batch, error) {
	if len(batch.Subjects) == 0 || anchor == "" {
		return graph.Batch{}, nil
	}
	skip := map[string]bool{}
	for _, subject := range batch.Subjects {
		same, err := e.sameReplayAnchor(ctx, owner, anchor, subject)
		if err != nil {
			return graph.Batch{}, err
		}
		if same {
			skip[subject.Ref] = true
		}
	}
	return attachReplayAnchor(batch, anchor, skip), nil
}

func (e *Engine) sameReplayAnchor(ctx context.Context, owner, anchor string, subject graph.SubjectInput) (bool, error) {
	if anchor == "" {
		return false, nil
	}
	if subject.ID != "" {
		return subject.ID == anchor, nil
	}
	key, value := replayIdentity(subject)
	if key == "" || value == "" {
		return false, nil
	}
	id, err := e.store.GraphSubjectID(ctx, owner, subject.Kind, key, value)
	if err != nil {
		return false, err
	}
	return id != "" && id == anchor, nil
}

func replayIdentity(subject graph.SubjectInput) (key, value string) {
	subject = graph.ClassifyRepositorySubject(subject)
	switch subject.Kind {
	case "repo":
		address, _ := subject.Attrs["url"].(string)
		value, _ = graph.NormalizeRepo(address)
		return "url", value
	case "file":
		value, _ = subject.Attrs["path"].(string)
		return "path", value
	case "url", "domain", "ip":
		value, _ = subject.Attrs[subject.Kind].(string)
		return subject.Kind, value
	default:
		return "", ""
	}
}

// Attach the observed subject to the existing scope anchor. A web pair can
// use its other endpoint if its first subject is already the anchor.
func attachReplayAnchor(batch graph.Batch, anchor string, skip map[string]bool) graph.Batch {
	for _, subject := range batch.Subjects {
		if !skip[subject.Ref] {
			batch.Links = []graph.LinkInput{{From: subject.Ref, To: anchor, Rel: replayRecordedWith}}
			return batch
		}
	}
	return graph.Batch{}
}
