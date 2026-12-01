package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/LubyRuffy/eino-tools/webfetch"
	"github.com/LubyRuffy/eino-tools/websearch"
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

func (rt *runtime) replayLocalReceipts(ctx context.Context, turn *store.Turn, anchor string) (string, error) {
	e := rt.engine
	const pageSize = 32
	tools := []string{websearch.ToolName, webfetch.ToolName, read.ToolName, write.ToolName, edit.ToolName}
	var cursor store.GraphReplayReceipt
	writes := 0
	for {
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		receipts, err := e.store.GraphReplayReceipts(ctx, turn, cursor, tools, pageSize)
		if err != nil {
			return "", err
		}
		for _, receipt := range receipts {
			evidence := []graph.Evidence{{ThreadID: turn.ThreadID, TurnID: receipt.TurnID, Seq: receipt.Seq}}
			base := localGraphBatch(receipt)
			if !base.Empty() {
				base.Evidence = evidence
				changed, err := e.applyReplayBatch(ctx, store.GraphCaller{
					ThreadID: turn.ThreadID, TurnID: turn.ID, ReceiptKey: receipt.Key(turn.ThreadID),
				}, base)
				if err != nil {
					return "", err
				}
				if changed {
					writes++
				}
			}
			if anchor == "" {
				anchor, err = e.store.EarliestGraphSubjectID(ctx, turn.ThreadID)
				if err != nil {
					return "", err
				}
			}
			join, err := e.localJoinBatch(ctx, turn.ThreadID, receipt, anchor)
			if err != nil {
				return "", err
			}
			if join.Empty() {
				continue
			}
			join.Evidence = evidence
			changed, err := e.applyReplayBatch(ctx, store.GraphCaller{
				ThreadID: turn.ThreadID, TurnID: turn.ID, ReceiptKey: receipt.JoinKey(turn.ThreadID),
			}, join)
			if err != nil {
				return "", err
			}
			if changed {
				writes++
			}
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

func (e *Engine) applyReplayBatch(ctx context.Context, caller store.GraphCaller, batch graph.Batch) (bool, error) {
	hash, err := store.HashGraphBatch(batch)
	if err != nil {
		return false, err
	}
	caller.ReceiptHash = hash
	unlock, err := e.lockGraphWrite(ctx, caller.TurnID)
	if err != nil {
		return false, err
	}
	defer unlock()
	_, replayed, err := e.store.ApplyGraph(ctx, caller, batch)
	return err == nil && !replayed, err
}

// The relation is a property of the stored URL. Search hits are leads; a
// transport receipt cannot establish what the target page says or who owns it.
func localGraphBatch(receipt store.GraphReplayReceipt) graph.Batch {
	if file := replayReceiptFile(receipt); file != "" {
		return fileGraphBatch(file)
	}
	var batch graph.Batch
	subjects := map[string]string{}
	ref := func(kind, value string) string {
		key := kind + ":" + value
		if existing := subjects[key]; existing != "" {
			return existing
		}
		id := "subject-" + strconv.Itoa(len(subjects)+1)
		subjects[key] = id
		batch.Subjects = append(batch.Subjects, graph.SubjectInput{Ref: id, Kind: kind, Attrs: map[string]any{kind: value}})
		return id
	}
	for _, address := range replayReceiptURLs(receipt) {
		u, err := url.Parse(strings.TrimSpace(address))
		if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || len(address) > graph.MaxEvidenceURL ||
			(!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
			continue
		}
		canonical, err := graph.NormalizeURL(address)
		if err != nil || subjects["url:"+canonical] != "" {
			continue
		}
		kind := "domain"
		host, err := graph.NormalizeDomain(u.Hostname())
		if err != nil {
			kind = "ip"
			host, err = graph.NormalizeIP(u.Hostname())
			if err != nil {
				continue
			}
		}
		batch.Links = append(batch.Links, graph.LinkInput{From: ref("url", canonical), To: ref(kind, host), Rel: "has_host"})
	}
	return batch
}

func replayReceiptURLs(receipt store.GraphReplayReceipt) []string {
	switch toolCallName(receipt.CallText) {
	case websearch.ToolName:
		var result struct {
			Results []struct{ URL string } `json:"results"`
		}
		if json.Unmarshal([]byte(receipt.Text), &result) != nil {
			return nil
		}
		addresses := make([]string, 0, len(result.Results))
		for _, item := range result.Results {
			addresses = append(addresses, item.URL)
		}
		return addresses
	case webfetch.ToolName:
		result := strings.TrimSpace(receipt.Text)
		if result == "" || strings.HasPrefix(strings.ToLower(result), "error:") {
			return nil
		}
		_, args, ok := strings.Cut(receipt.CallText, "(")
		var target struct{ URL string }
		if ok && strings.HasSuffix(args, ")") && json.Unmarshal([]byte(strings.TrimSuffix(args, ")")), &target) == nil {
			return []string{target.URL}
		}
	}
	return nil
}

func (e *Engine) localJoinBatch(ctx context.Context, owner string, receipt store.GraphReplayReceipt, anchor string) (graph.Batch, error) {
	var batch graph.Batch
	urls := false
	if file := replayReceiptFile(receipt); file != "" {
		batch = fileAncestorBatch(file)
	} else {
		batch = localGraphBatch(receipt)
		batch.Links = nil
		urls = true
	}
	if len(batch.Subjects) == 0 {
		return graph.Batch{}, nil
	}
	skip := map[string]bool{}
	if anchor != "" {
		for _, subject := range batch.Subjects {
			same, err := e.sameReplayAnchor(ctx, owner, anchor, subject)
			if err != nil {
				return graph.Batch{}, err
			}
			if same {
				skip[subject.Ref] = true
			}
		}
	}
	return attachReplayAnchor(batch, anchor, urls, func(subject graph.SubjectInput) bool { return skip[subject.Ref] }), nil
}

func (e *Engine) sameReplayAnchor(ctx context.Context, owner, anchor string, subject graph.SubjectInput) (bool, error) {
	if anchor == "" {
		return false, nil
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
	switch subject.Kind {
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

// attachReplayAnchor links each separate root in the batch to the task anchor.
// Web roots are the page addresses, because each address already carries its
// host. A file root is the file, because its parent chain is already linked.
// When that root is the anchor itself, another subject in the batch takes the
// link so the connectivity receipt is still stored.
func attachReplayAnchor(batch graph.Batch, anchor string, urls bool, isAnchor func(graph.SubjectInput) bool) graph.Batch {
	if isAnchor == nil {
		isAnchor = func(graph.SubjectInput) bool { return false }
	}
	root := func(subject graph.SubjectInput) bool {
		if urls {
			return subject.Kind == "url"
		}
		return subject.Ref == "file"
	}
	if anchor != "" {
		added := false
		for _, subject := range batch.Subjects {
			if !root(subject) || isAnchor(subject) {
				continue
			}
			batch.Links = append(batch.Links, graph.LinkInput{From: subject.Ref, To: anchor, Rel: replayRecordedWith})
			added = true
		}
		if !added {
			for _, subject := range batch.Subjects {
				if isAnchor(subject) {
					continue
				}
				batch.Links = append(batch.Links, graph.LinkInput{From: subject.Ref, To: anchor, Rel: replayRecordedWith})
				break
			}
		}
	}
	if len(batch.Links) == 0 {
		return graph.Batch{}
	}
	return batch
}
