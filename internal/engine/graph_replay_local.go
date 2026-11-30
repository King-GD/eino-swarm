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

func (rt *runtime) replayGraphLocally(ctx context.Context, turn *store.Turn) (string, error) {
	e := rt.engine
	if err := e.clearGraphForReplay(ctx, turn); err != nil {
		return "", err
	}
	const pageSize = 32
	tools := []string{websearch.ToolName, webfetch.ToolName, read.ToolName, write.ToolName, edit.ToolName}
	var cursor store.GraphReplayReceipt
	writes := 0
	for {
		receipts, err := e.store.GraphReplayReceipts(ctx, turn, cursor, tools, pageSize)
		if err != nil {
			return "", err
		}
		for _, receipt := range receipts {
			batch := localGraphBatch(receipt)
			if batch.Empty() {
				continue
			}
			batch.Evidence = []graph.Evidence{{ThreadID: turn.ThreadID, TurnID: receipt.TurnID, Seq: receipt.Seq}}
			caller := store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID, ReceiptKey: receipt.Key(turn.ThreadID)}
			changed, err := e.applyReplayBatch(ctx, caller, batch)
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
	unlock, err := e.lockGraphWrite(ctx, caller.TurnID, true)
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
