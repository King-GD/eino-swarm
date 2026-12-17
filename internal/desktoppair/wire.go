package desktoppair

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/pairing"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
	"github.com/LubyRuffy/pairlink/protocol"
)

const wireVersion = 1
const messageLimit = 61 << 10

type Error struct {
	Kind    string `json:"code"`
	Message string `json:"error"`
}

func (e *Error) Error() string    { return e.Message }
func (e *Error) PeerCode() string { return e.Kind }

func Code(err error) string {
	var coded interface{ PeerCode() string }
	if errors.As(err, &coded) {
		return coded.PeerCode()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "unavailable"
}

func (s *Service) control(ctx context.Context, auth authority, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, auth.origin+controlPath+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+auth.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return &Error{Kind: "unsupported", Message: "This Gateway or device does not support desktop collaboration"}
	case http.StatusConflict:
		return &Error{Kind: "offline", Message: "The target desktop is offline or changed"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{Kind: "denied", Message: "Desktop collaboration authorization was denied"}
	default:
		return &Error{Kind: "unavailable", Message: "Desktop collaboration Gateway is unavailable"}
	}
	if out == nil {
		return nil
	}
	var response struct {
		Data json.RawMessage `json:"data"`
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 128<<10))
	if err := dec.Decode(&response); err != nil || len(response.Data) == 0 || json.Unmarshal(response.Data, out) != nil {
		return errInvalidResponse
	}
	return nil
}

type request struct {
	Version int             `json:"version"`
	ID      uint64          `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type response struct {
	Version int             `json:"version"`
	ID      uint64          `json:"id"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *Error          `json:"failure,omitempty"`
}

func (r *receiver) serve(s *Service, link *client.Link) {
	ctx, cancel := context.WithTimeout(r.ctx, callTimeout)
	var peer Device
	check := map[string]string{"pub": crypto.PublicBase64(link.PeerPub), "session_id": link.SessionID()}
	err := s.control(ctx, r.authority, http.MethodPost, "/authorize", check, &peer)
	cancel()
	if err != nil || !validDeviceID(peer.ID) || peer.ID == r.id || s.handle == nil {
		return
	}
	idle := time.NewTimer(35 * time.Second)
	defer idle.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-idle.C:
			return
		case raw := <-link.Recv():
			var req request
			if len(raw) == 0 || len(raw) > messageLimit || json.Unmarshal(raw, &req) != nil || req.Version != wireVersion {
				return
			}
			if req.Op == "close" {
				return
			}
			auth, unavailable := s.authority()
			if auth != r.authority || unavailable != "" {
				return
			}
			call, done := context.WithTimeout(r.ctx, callTimeout)
			data, err := s.handle(call, peer.ID, req.Op, req.Payload)
			done()
			reply := response{Version: wireVersion, ID: req.ID}
			if err == nil {
				reply.Data, err = json.Marshal(data)
			}
			if err != nil {
				var display interface{ PeerCode() string }
				message := "The remote operation could not be completed"
				if errors.As(err, &display) {
					message = err.Error()
				}
				reply.Error = &Error{Kind: Code(err), Message: message}
			}
			frame, err := json.Marshal(reply)
			if err != nil || len(frame) > messageLimit {
				frame, _ = json.Marshal(response{Version: wireVersion, ID: req.ID, Error: &Error{Kind: "too_large", Message: "The response exceeds the peer frame budget"}})
			}
			if link.Send(frame) != nil {
				return
			}
			idle.Reset(35 * time.Second)
		}
	}
}

// Session is an authenticated request stream. Each frame gets its own reply.
type Session struct {
	service *Service
	source  *receiver
	conn    *client.Conn
	link    *client.Link
	mu      sync.Mutex
	id      uint64
	lane    int
	closed  bool
}

func (s *Service) Open(ctx context.Context, device string) (*Session, error) {
	if !validDeviceID(device) {
		return nil, &Error{Kind: "bad_request", Message: "Invalid target device"}
	}
	r, state := s.receiver()
	if r == nil {
		return nil, &Error{Kind: state, Message: "Desktop collaboration is not connected"}
	}
	if device == r.id {
		return nil, &Error{Kind: "bad_request", Message: "Select another desktop"}
	}
	attempt, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	stop := context.AfterFunc(r.ctx, cancel)
	defer stop()
	var lane int
	select {
	case <-attempt.Done():
		return nil, attempt.Err()
	case lane = <-s.lanes:
	}
	success := false
	defer func() {
		if !success {
			s.lanes <- lane
		}
	}()
	id, err := peerIdentity(r.authority, lane)
	if err != nil {
		return nil, err
	}
	var ticket struct {
		Ticket  string `json:"ticket"`
		HostPub string `json:"host_pub"`
		Session string `json:"session_id"`
	}
	body := map[string]string{"device_id": device, "pub": crypto.PublicBase64(id.Public())}
	if err := s.control(attempt, r.authority, http.MethodPost, "/connect", body, &ticket); err != nil {
		return nil, err
	}
	host, pubErr := crypto.ParsePublic(ticket.HostPub)
	session, sidErr := hex.DecodeString(ticket.Session)
	if pubErr != nil || sidErr != nil || len(session) != protocol.SessionIDSize || len(ticket.Ticket) == 0 || len(ticket.Ticket) > 256 {
		return nil, errInvalidResponse
	}
	conn, err := client.Dial(attempt, client.Config{HubURL: r.origin + relayPath, Token: ticket.Ticket, Identity: id, DisableUDP: true, HTTPClient: s.http})
	if err != nil {
		return nil, &Error{Kind: "offline", Message: "Could not connect to the target relay"}
	}
	link, err := pairing.OpenInitiator(attempt, conn, host, session)
	if err != nil {
		_ = conn.Close()
		return nil, &Error{Kind: "offline", Message: "Could not establish the encrypted desktop session"}
	}
	success = true
	return &Session{service: s, source: r, conn: conn, link: link, lane: lane}, nil
}

// Call describes one request and its response destination.
type Call struct {
	Op      string
	Payload any
	Reply   any
}

// Call waits for a single authenticated response.
func (s *Session) Call(ctx context.Context, op string, payload any, out any) error {
	return s.Batch(ctx, []Call{{Op: op, Payload: payload, Reply: out}})
}

// Batch pipelines a bounded number of requests, below Pairlink's inbox size.
// The remote engine handles requests in order. A failed write batch may have
// applied a prefix; its caller uses resumable operation IDs to reconcile.
func (s *Session) Batch(ctx context.Context, calls []Call) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(calls) == 0 || len(calls) > 12 {
		return &Error{Kind: "bad_request", Message: "Invalid peer request batch"}
	}
	if actual, _ := s.service.receiver(); s.closed || actual != s.source {
		return &Error{Kind: "offline", Message: "Desktop authority changed"}
	}
	frames := make([][]byte, 0, len(calls))
	first := s.id + 1
	for index, call := range calls {
		if call.Op == "" || call.Op == "close" {
			return &Error{Kind: "bad_request", Message: "Invalid peer operation"}
		}
		body, err := json.Marshal(call.Payload)
		if err != nil {
			return err
		}
		frame, err := json.Marshal(request{Version: wireVersion, ID: first + uint64(index), Op: call.Op, Payload: body})
		if err != nil {
			return err
		}
		if len(frame) > messageLimit {
			return &Error{Kind: "too_large", Message: "The request exceeds the peer frame budget"}
		}
		frames = append(frames, frame)
	}
	s.id += uint64(len(calls))
	wait, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	for _, frame := range frames {
		if err := wait.Err(); err != nil {
			return err
		}
		if err := s.source.ctx.Err(); err != nil {
			return err
		}
		if err := s.link.Send(frame); err != nil {
			return &Error{Kind: "offline", Message: "The desktop connection was interrupted"}
		}
	}
	for index, call := range calls {
		if err := s.readReply(wait, first+uint64(index), call.Reply); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) readReply(ctx context.Context, id uint64, out any) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.source.ctx.Done():
			return &Error{Kind: "offline", Message: "Desktop authority changed"}
		case raw := <-s.link.Recv():
			var reply response
			if len(raw) == 0 || len(raw) > messageLimit || json.Unmarshal(raw, &reply) != nil || reply.Version != wireVersion {
				return errInvalidResponse
			}
			if reply.ID < id {
				continue
			}
			if reply.ID != id {
				return errInvalidResponse
			}
			if reply.Error != nil {
				return reply.Error
			}
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(reply.Data, out); err != nil {
				return fmt.Errorf("%w: %v", errInvalidResponse, err)
			}
			return nil
		}
	}
}

func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	defer func() { s.service.lanes <- s.lane }()
	if s.conn.Connected() {
		frame, _ := json.Marshal(request{Version: wireVersion, Op: "close"})
		_ = s.link.Send(frame)
	}
	_ = s.conn.Close()
}
