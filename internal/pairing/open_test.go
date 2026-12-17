package pairing

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/protocol"
)

type pendingSetup struct {
	notify func(*client.Link)
	open   func() (*client.Link, error)
}

func (p *pendingSetup) OnLink(fn func(*client.Link)) { p.notify = fn }
func (p *pendingSetup) OpenInitiator(context.Context, []byte, []byte) (*client.Link, error) {
	return p.open()
}

func TestFirstSendWaitsForSetupOnTheSameLink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		link := &client.Link{PeerPub: []byte("peer")}
		conn := &pendingSetup{open: func() (*client.Link, error) { return link, nil }}
		sent := make(chan *client.Link, 1)
		go func() {
			ready, err := OpenInitiator(t.Context(), conn, link.PeerPub, make([]byte, protocol.SessionIDSize))
			if err != nil {
				t.Errorf("setup: %v", err)
			}
			sent <- ready
		}()
		synctest.Wait()
		if len(sent) != 0 || conn.notify == nil {
			t.Fatal("link visible before setup completed")
		}
		notify := conn.notify
		notify(link)
		if got := <-sent; got != link || conn.notify != nil {
			t.Fatal("wrong link or callback not detached")
		}
		// Pairlink can capture a callback before it is detached. Neither a
		// duplicate nor a late callback may block its read loop.
		notify(link)
		notify(link)
	})
}

func TestSetupCanCompleteBeforeTheInitiatorReturns(t *testing.T) {
	link := &client.Link{PeerPub: []byte("peer")}
	session := make([]byte, protocol.SessionIDSize)
	failed := errors.New("open failed")
	for _, tt := range []struct {
		name    string
		event   *client.Link
		peer    []byte
		session []byte
		openErr error
		want    bool
	}{
		{"same", link, link.PeerPub, session, nil, true},
		{"different instance", &client.Link{PeerPub: link.PeerPub}, link.PeerPub, session, nil, false},
		{"absent", nil, link.PeerPub, session, nil, false},
		{"wrong peer", link, []byte("other"), session, nil, false},
		{"wrong session", link, link.PeerPub, append([]byte{1}, session[1:]...), nil, false},
		{"failed", link, link.PeerPub, session, failed, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn := &pendingSetup{}
			conn.open = func() (*client.Link, error) {
				if conn.notify != nil {
					conn.notify(tt.event)
				}
				return link, tt.openErr
			}
			got, err := OpenInitiator(t.Context(), conn, tt.peer, tt.session)
			if tt.want && (err != nil || got != link) {
				t.Fatalf("wanted original link, got %p, err %v", got, err)
			}
			if !tt.want && (err == nil || got != nil) {
				t.Fatalf("unexpected admission: %p, err %v", got, err)
			}
			if conn.notify != nil || (tt.openErr != nil && !errors.Is(err, failed)) {
				t.Fatalf("link %p, err %v, still listening %t", got, err, conn.notify != nil)
			}
		})
	}
}

func TestCancelledSetupNeverAdmitsTheFirstSend(t *testing.T) {
	for _, when := range []string{"before", "during", "ready"} {
		t.Run(when, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				link := &client.Link{PeerPub: []byte("peer")}
				conn := &pendingSetup{}
				conn.open = func() (*client.Link, error) {
					if when == "before" {
						t.Error("opened after cancellation")
					}
					if when == "ready" && conn.notify != nil {
						conn.notify(link)
						cancel()
					}
					return link, nil
				}
				if when == "before" {
					cancel()
				}
				result := make(chan error, 1)
				go func() {
					got, err := OpenInitiator(ctx, conn, link.PeerPub, make([]byte, protocol.SessionIDSize))
					if got != nil {
						t.Error("acquired a cancelled link")
					}
					result <- err
				}()
				synctest.Wait()
				cancel()
				if err := <-result; !errors.Is(err, context.Canceled) || conn.notify != nil {
					t.Fatalf("cancellation: %v, still listening %t", err, conn.notify != nil)
				}
			})
		})
	}
}
