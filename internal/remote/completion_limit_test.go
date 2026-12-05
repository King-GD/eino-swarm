package remote

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestCompletionLimitRoundTripWithoutHostSecrets(t *testing.T) {
	e := testEngine(t)
	read := Handle(e, config.RemoteConfig{}, Request{ID: "read", Op: OpGetCompletionLimit}, "relay", "test")
	if !read.OK || read.MaxCompletionTokens == nil || *read.MaxCompletionTokens != config.DefaultMaxCompletionTokens {
		t.Fatalf("default completion limit: %+v", read)
	}
	raw, _ := json.Marshal(read)
	for _, secret := range []string{"api_key", "base_url", "sk-"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("completion limit reply leaked %q: %s", secret, raw)
		}
	}

	raised := 128000
	saved := Handle(e, config.RemoteConfig{}, Request{
		ID: "save", Op: OpSetCompletionLimit, MaxCompletionTokens: &raised,
	}, "relay", "test")
	if !saved.OK || saved.MaxCompletionTokens == nil || *saved.MaxCompletionTokens != raised {
		t.Fatalf("saved completion limit: %+v", saved)
	}
	if e.Config().Swarm.MaxCompletionTokens != raised {
		t.Fatalf("live config = %d", e.Config().Swarm.MaxCompletionTokens)
	}

	readback := Handle(e, config.RemoteConfig{}, Request{ID: "readback", Op: OpGetCompletionLimit}, "relay", "test")
	if !readback.OK || readback.MaxCompletionTokens == nil || *readback.MaxCompletionTokens != raised {
		t.Fatalf("readback: %+v", readback)
	}
}

func TestCompletionLimitRejectsInvalidValuesAtomically(t *testing.T) {
	e := testEngine(t)
	before := e.Config().Swarm.MaxCompletionTokens
	for _, bad := range []*int{nil, intPtr(0), intPtr(-1)} {
		resp := Handle(e, config.RemoteConfig{}, Request{
			ID: "bad", Op: OpSetCompletionLimit, MaxCompletionTokens: bad,
		}, "relay", "test")
		if resp.OK || resp.Code != "bad_request" {
			t.Fatalf("invalid %+v: %+v", bad, resp)
		}
		if e.Config().Swarm.MaxCompletionTokens != before {
			t.Fatalf("invalid write mutated live config to %d", e.Config().Swarm.MaxCompletionTokens)
		}
	}
}

func intPtr(n int) *int { return &n }
