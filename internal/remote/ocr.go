package remote

import (
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The log preview is bounded. Only a completed OCR event from this thread
// and turn can be expanded. Offsets count code points, not UTF-8 bytes.
func handleOCRText(st *store.Store, req Request, path, sessionID string) Response {
	ev, err := st.GetEvent(req.ThreadID, req.FromEventSeq)
	if err != nil || ev.Kind != engine.KindOCRPage || ev.Err != "" || ev.TurnID != req.ExpectedTurn || req.ExpectedTurn == "" {
		return fail(req.ID, path, sessionID, "not_found", "OCR page not found")
	}
	text := []rune(ev.Text)
	if req.Offset < 0 || req.Offset >= int64(len(text)) {
		return fail(req.ID, path, sessionID, "bad_request", "invalid OCR offset")
	}
	end := min(len(text), int(req.Offset)+8192)
	resp := okBase(req.ID, path, sessionID)
	resp.OCRText = &OCRTextView{Text: string(text[req.Offset:end]), Next: end, More: end < len(text)}
	return resp
}

type OCRTextView struct {
	Text string `json:"text"`
	Next int    `json:"next"`
	More bool   `json:"more"`
}
