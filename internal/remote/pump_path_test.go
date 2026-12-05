package remote

import (
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/pairlink/protocol"
)

// A phone that punches through on the LAN must see path=direct on the next
// RPC reply. Freezing the dial-time snapshot leaves Settings and the chip on
// "relay" even while the host already sends over UDP.
func TestLinkPumpReportsLivePathAfterDirectUpgrade(t *testing.T) {
	var live atomic.Value
	live.Store(protocol.PathRelay)

	var replies []Response
	pump := &LinkPump{
		eng:       testEngine(t),
		cfg:       config.RemoteConfig{},
		path:      protocol.PathRelay,
		pathFn:    func() string { return live.Load().(string) },
		sessionID: "sess",
		stage:     NewStaging(),
		send: func(raw []byte) error {
			var resp Response
			if err := json.Unmarshal(raw, &resp); err != nil {
				t.Fatal(err)
			}
			replies = append(replies, resp)
			return nil
		},
	}

	req, _ := json.Marshal(Request{V: ProtocolV, ID: "before", Op: OpMeta})
	pump.Dispatch(req)
	if len(replies) != 1 || replies[0].Path != protocol.PathRelay {
		t.Fatalf("before upgrade: %+v", replies)
	}

	live.Store(protocol.PathDirect)
	req, _ = json.Marshal(Request{V: ProtocolV, ID: "after", Op: OpMeta})
	pump.Dispatch(req)
	if len(replies) != 2 || replies[1].Path != protocol.PathDirect {
		t.Fatalf("after upgrade must prefer live path: %+v", replies)
	}
}
