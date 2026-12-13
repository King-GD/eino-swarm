package remote

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

type lanFailure struct {
	Side    string `json:"side"`
	Session string `json:"session"`
	Peer    string `json:"peer"`
	Attempt string `json:"attempt"`
	Stage   string `json:"stage"`
	Reason  string `json:"reason"`
}

func (group *hostLinkGroup) startLANReports(hub, token string) {
	origin, err := config.RemoteOrigin(hub)
	if err != nil || token == "" {
		return
	}
	group.reports = make(chan lanFailure, 16)
	group.wg.Go(func() {
		client := newLoginClient()
		client.Timeout = 3 * time.Second
		for {
			select {
			case <-group.ctx.Done():
				return
			case event := <-group.reports:
				raw, _ := json.Marshal(event)
				req, err := http.NewRequestWithContext(group.ctx, http.MethodPost, origin+"/pairlink/v1/lan-failure", bytes.NewReader(raw))
				if err != nil {
					continue
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				if resp, err := client.Do(req); err == nil {
					resp.Body.Close()
				}
			}
		}
	})
}

func (r *hostLAN) report(attempt, stage, reason string) {
	if len(attempt) != 32 || r.reports == nil {
		return
	}
	if _, err := hex.DecodeString(attempt); err != nil {
		return
	}
	event := r.identity
	event.Attempt, event.Stage, event.Reason = attempt, stage, reason
	select {
	case r.reports <- event:
	default:
	}
}
