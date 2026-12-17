package provider

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// ErrIdleTimeout is a model call that produced headers (or earlier
// chunks) and then went silent. Distinct from a total http.Client.Timeout,
// which would also kill a thinking stream that is still emitting tokens.
var ErrIdleTimeout = errors.New("provider: stream idle timeout")

// IdleTimeoutError is how long the model stayed silent. errors.Is(err,
// ErrIdleTimeout) holds through eino's "failed to receive stream chunk" wrap.
type IdleTimeoutError struct {
	Idle time.Duration
}

func (e IdleTimeoutError) Error() string {
	return fmt.Sprintf("%v after %s", ErrIdleTimeout, e.Idle)
}

func (e IdleTimeoutError) Unwrap() error { return ErrIdleTimeout }

// FirstByteTimeoutError retains the configured response-header wait through
// the HTTP and model adapters so the transcript reports the actual budget.
type FirstByteTimeoutError struct {
	Wait time.Duration
	Err  error
}

func (e FirstByteTimeoutError) Error() string {
	return fmt.Sprintf("provider: no first byte within %s: %v", e.Wait, e.Err)
}

func (e FirstByteTimeoutError) Unwrap() error { return e.Err }

// chatHTTPClient bounds silence, not the whole streamed body.
//
// eino's ChatModelConfig.Timeout becomes http.Client.Timeout, and that clock
// includes reading the body. A reasoning model that thinks for longer than
// the setting dies mid-thought with "failed to receive stream chunk: context
// deadline exceeded (Client.Timeout …)", even while tokens are still arriving.
// The first byte gets its own budget. After headers arrive, silence
// between chunks gets `idle`. A live stream can outlast the first-byte cap.
func chatHTTPClient(idle, firstByte time.Duration) *http.Client {
	return chatHTTPClientWithRequestBudget(idle, firstByte, nil)
}

func chatHTTPClientWithRequestBudget(idle, firstByte time.Duration, budget *modelRequestBudget) *http.Client {
	if idle <= 0 {
		idle = config.DefaultRequestTimeout
	}
	if firstByte <= 0 {
		firstByte = config.DefaultFirstByteTimeout
	}
	deadlineOnly := &idleTransport{
		base: oneModelSubmission{base: chatTransport(0)}, idle: idle,
		firstByte: firstByte, requestBudget: budget,
	}
	return &http.Client{
		Transport: &idleTransport{
			base: chatTransport(firstByte), idle: idle, firstByte: firstByte,
			requestBudget: budget, deadlineOnly: deadlineOnly,
		},
		CheckRedirect: modelRedirectPolicy,
	}
}

func modelRedirectPolicy(req *http.Request, via []*http.Request) error {
	if singleGenerateDeadline(req.Context()) {
		return http.ErrUseLastResponse
	}
	// Preserve net/http's default redirect limit for ordinary requests.
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

func chatTransport(firstByte time.Duration) *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: firstByte,
	}
}

type oneModelSubmission struct {
	base http.RoundTripper
}

func (t oneModelSubmission) RoundTrip(req *http.Request) (*http.Response, error) {
	// Keep the original request available to instrumentation. The wire
	// transport cannot reopen a POST body after dispatch is uncertain.
	wire := req.Clone(req.Context())
	wire.GetBody = nil
	return t.base.RoundTrip(wire)
}

type idleTransport struct {
	base          http.RoundTripper
	idle          time.Duration
	firstByte     time.Duration
	requestBudget *modelRequestBudget
	deadlineOnly  *idleTransport
}

func (t *idleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req, err := replayable(req)
	if err != nil {
		return nil, err
	}
	if t.deadlineOnly != nil && singleGenerateDeadline(req.Context()) {
		return t.deadlineOnly.roundTrip(req)
	}
	ctx := req.Context()
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	resp, err := t.roundTrip(req.WithContext(httptrace.WithClientTrace(ctx, trace)))
	if err == nil || req.GetBody == nil || ctx.Err() != nil || ctx.Value(isolatedRecoveryKey{}) == true {
		return resp, err
	}
	// A Gateway POST can start hosted work before returning headers. Only
	// callers outside a negotiated tool stream may use the legacy header reconnect.
	observeGateway, _ := ctx.Value(gatewayToolObserverKey{}).(func(GatewayToolLifecycle))
	retryHeaders := observeGateway == nil && headerWaitTimedOut(err)
	if !retryHeaders && !preDispatchDialTimedOut(err, connected.Load()) {
		return resp, err
	}
	if wait, ok := ctx.Value(reconnectBackoffKey{}).(func() error); ok {
		if waitErr := wait(); waitErr != nil {
			return nil, waitErr
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	next := req.Clone(ctx)
	next.Close = true
	body, berr := req.GetBody()
	if berr != nil {
		return nil, err
	}
	next.Body = body
	next.GetBody = req.GetBody
	return t.roundTrip(next)
}

func preDispatchDialTimedOut(err error, connected bool) bool {
	// A dialer's own deadline can satisfy errors.Is(context.DeadlineExceeded).
	// Once even one connection was assigned, earlier writes are uncertain.
	var dial *net.OpError
	return !connected && errors.As(err, &dial) && dial.Op == "dial" && dial.Timeout()
}

func (t *idleTransport) roundTrip(req *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		if headerWaitTimedOut(err) {
			return nil, FirstByteTimeoutError{Wait: t.firstByte, Err: err}
		}
		return nil, err
	}
	if resp != nil && resp.Body != nil {
		resp.Body = newIdleBody(resp.Body, t.idle)
		outcome := outcomeFor(req.Context())
		outcome.observeHTTP(req, resp)
		if completion, _ := req.Context().Value(streamCompletionKey{}).(*streamCompletion); completion != nil {
			completion.requestID = streamRequestID(resp.Header)
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				completion.http.Store(true)
				resp.Body = &streamCompletionBody{ReadCloser: resp.Body, completion: completion, ctx: req.Context(), http2: resp.ProtoMajor == 2}
			}
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && req.Context().Value(chatStreamKey{}) == true {
			resp.Body = &chatHeartbeatBody{ReadCloser: resp.Body, reader: bufio.NewReader(resp.Body), observation: chatObservation{outcome: outcome}}
		}
	}
	if resp != nil {
		if t.requestBudget != nil {
			t.requestBudget.observe(req, resp.Header)
		}
		observeRouteResponse(req, resp, started, t.firstByte)
	}
	return resp, nil
}

func replayable(req *http.Request) (*http.Request, error) {
	if req.Body == nil || req.GetBody != nil {
		return req, nil
	}
	raw, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(raw)), nil
	}
	req.Body, err = req.GetBody()
	return req, err
}

func headerWaitTimedOut(err error) bool {
	return err != nil && strings.Contains(err.Error(), "timeout awaiting response headers")
}

type idleBody struct {
	inner io.ReadCloser
	idle  time.Duration

	mu       sync.Mutex
	timer    *time.Timer
	deadline time.Time
	timedOut bool
	closed   bool
}

func newIdleBody(inner io.ReadCloser, idle time.Duration) *idleBody {
	b := &idleBody{inner: inner, idle: idle, deadline: time.Now().Add(idle)}
	b.timer = time.AfterFunc(idle, b.onIdle)
	return b
}

func (b *idleBody) onIdle() {
	b.mu.Lock()
	// Reset cannot recall a callback that has already been dispatched. Only
	// the deadline from the latest successful read may close the transport.
	if b.closed || b.timedOut || time.Now().Before(b.deadline) {
		b.mu.Unlock()
		return
	}
	b.timedOut = true
	b.mu.Unlock()
	// Closing unblocks a Read waiting for the next chunk.
	_ = b.inner.Close()
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.inner.Read(p)
	b.mu.Lock()
	timedOut := b.timedOut
	if n > 0 && !timedOut && !b.closed {
		b.deadline = time.Now().Add(b.idle)
		b.timer.Reset(b.idle)
	}
	b.mu.Unlock()
	if timedOut && err != nil {
		return n, IdleTimeoutError{Idle: b.idle}
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.mu.Lock()
	b.closed = true
	if b.timer != nil {
		b.timer.Stop()
	}
	b.mu.Unlock()
	return b.inner.Close()
}
