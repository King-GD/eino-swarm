package remote

import (
	"bytes"
	"encoding/json"
	"strings"
)

const lanReceiptLimit = 16

// lanReceipts retains recent direct mutation results until the same Pairlink
// session finishes. A missing receipt does not establish that work ran.
type lanReceipts struct {
	order   []string
	replies map[string]json.RawMessage
}

func (r *lanReceipts) has(id string) bool {
	_, exists := r.replies[id]
	return exists
}

func (r *lanReceipts) expect(id string) {
	if len(id) > 128 {
		return
	}
	if r.replies == nil {
		r.replies = make(map[string]json.RawMessage)
	}
	if len(r.order) == lanReceiptLimit {
		delete(r.replies, r.order[0])
		r.order = r.order[1:]
	}
	r.order = append(r.order, id)
	r.replies[id] = nil
}

func (r *lanReceipts) record(raw []byte) {
	// Reserve space for the encrypted relay control wrapper and its IDs.
	if len(r.replies) == 0 || len(raw) > sealedPlaintextLimit-512 {
		return
	}
	var response struct {
		ID string `json:"id"`
		Op string `json:"op"`
	}
	if json.Unmarshal(raw, &response) == nil && response.Op != OpSideChatDelta && r.has(response.ID) && len(r.replies[response.ID]) == 0 {
		r.replies[response.ID] = bytes.Clone(raw)
	}
}

func (r *lanReceipts) find(id string) json.RawMessage {
	return r.replies[id]
}

func lanReceiptOp(op string) bool {
	switch strings.TrimSpace(op) {
	case OpStart, OpPlanningInput, OpFollowupSelection, OpSend, OpSteer, OpStop, OpAnswer, OpContinue, OpDeliver, OpEditInput, OpRetryFailed,
		OpRunNow, OpCancelWait, OpResumeGoal, OpPreempt, OpRead, OpPut, OpSetProductMode,
		OpFollowupDrop, OpFollowupSteer, OpTune, OpProjectCreate, OpProjectUpdate, OpSetTimeouts,
		OpSetCompletionLimit, OpSideChat, OpSideChatCancel, OpGraphMerge, OpGraphExtract, OpGraphEnrich,
		OpGraphCorrect, OpTaskPanelClose, OpAudioTranscribe, OpAudioSpeech, OpAudioCancel:
		return true
	default:
		return false
	}
}
