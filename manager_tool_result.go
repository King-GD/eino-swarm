package swarm

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// Select the manager-visible result before spending a prepared wait receipt.
// Publish its history and collection together for Registry snapshot readers.
func (r *Registry) finishManagerToolResult(parent, ctx context.Context, tc *adk.ToolContext, out string, err error,
	wait <-chan managerWaitReceipt,
) (string, error) {
	out, err = r.preemptToolResult(parent, ctx, out, err)
	history := r.checkpointManagerToolResult(ctx, tc.CallID, out)
	r.appendHistoryToolResult(tc, history, err, acceptedWaitCollections(wait, history, err)...)
	return out, err
}

func (r *Registry) appendHistoryToolResult(tc *adk.ToolContext, content string, runErr error, collections ...workerCollection) {
	if tc == nil || strings.TrimSpace(tc.CallID) == "" {
		return
	}
	text := content
	if runErr != nil && strings.TrimSpace(text) == "" {
		text = runErr.Error()
	}
	msg := schema.ToolMessage(text, tc.CallID, schema.WithToolName(tc.Name))
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.hist {
		if m != nil && m.Role == schema.Tool && m.ToolCallID == tc.CallID {
			return
		}
	}
	r.hist = append(r.hist, msg)
	for _, token := range collections {
		r.collectWorkerLocked(token, false)
	}
}
