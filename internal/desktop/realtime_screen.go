package desktop

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Only an engine-origin frame can request the system chooser. A frame read
// also requires the per-selection token. Recheck origin at delivery because
// the active document may have changed since the native request.
func handleRealtimeScreen(expected string, window application.Window, message string, origin *application.OriginInfo, capture func(action, token string) string) bool {
	if window == nil || len(message) > 512 || !strings.Contains(message, "zwai:realtime-screen") {
		return false
	}
	var req struct{ Type, RequestID, Token, Action string }
	if json.Unmarshal([]byte(message), &req) != nil || req.Type != "zwai:realtime-screen" {
		return false
	}
	if origin == nil || !origin.IsMainFrame || !sameDirectoryOrigin(expected, origin.Origin) || (origin.TopOrigin != "" && !sameDirectoryOrigin(expected, origin.TopOrigin)) {
		return true
	}
	if len(req.RequestID) == 0 || len(req.RequestID) > 64 || len(req.Token) != 32 {
		return true
	}
	if _, err := hex.DecodeString(req.Token); err != nil {
		return true
	}
	switch req.Action {
	case "start", "status", "frame", "stop":
	default:
		return true
	}
	u, _ := url.Parse(expected)
	target, _ := json.Marshal(u.Scheme + "://" + u.Host)
	data, _ := json.Marshal(map[string]string{"requestId": req.RequestID, "result": capture(req.Action, req.Token)})
	window.ExecJS(fmt.Sprintf(`if(window.location.origin===%s){window.dispatchEvent(new CustomEvent("zwai:realtime-screen-result",{detail:%s}));}`, target, data))
	return true
}
