// Package pairing opens dedicated initiating Pairlink connections.
package pairing

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"

	"github.com/LubyRuffy/pairlink/client"
)

// Initiator is a newly dialed connection dedicated to one outgoing session.
type Initiator interface {
	OnLink(func(*client.Link))
	OpenInitiator(context.Context, []byte, []byte) (*client.Link, error)
}

// OpenInitiator waits for Pairlink's setup writes to finish before the caller
// can send its first request. The pinned client publishes the link to its
// polling opener before writing discovery. OnLink runs after that write.
// Use only on a fresh connection with no other OnLink owner.
func OpenInitiator(ctx context.Context, conn Initiator, peer, session []byte) (*client.Link, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ready := make(chan *client.Link, 1)
	conn.OnLink(func(link *client.Link) {
		// A callback may precede the return from OpenInitiator or outlive
		// cancellation. Never block Pairlink's reader on the caller.
		select {
		case ready <- link:
		default:
		}
	})
	defer conn.OnLink(nil)
	link, err := conn.OpenInitiator(ctx, peer, session)
	if err != nil {
		return nil, err
	}
	var installed *client.Link
	select {
	case installed = <-ready:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if link == nil || installed != link || !bytes.Equal(link.PeerPub, peer) || link.SessionID() != hex.EncodeToString(session) {
		return nil, errors.New("pairing: connection setup did not match the requested session")
	}
	return link, nil
}
