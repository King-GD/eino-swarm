package remote

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
)

// lagCheckInterval matches the SSE path: a stored event dropped for a
// slow phone must be replayed, not forgotten.
var lagCheckInterval = 200 * time.Millisecond

// watchLagged is the subscriber overflow check. Tests force it so the
// ticker path does not depend on filling engine.subscriberBuffer.
var watchLagged = func(sub *engine.Subscription) bool { return sub.Lagged() }

// readWatchHistory is last-turn (or replay) for a new watch. Tests fail it
// after GetThread so a closed store cannot hide this path — GetThread
// would 404 first.
var readWatchHistory = func(p *LinkPump, threadID string, since int64) ([]store.Event, bool, error) {
	return p.watchHistory(threadID, since)
}

// LinkPump is one device connection: RPC on Recv, watch pushes on Send.
type LinkPump struct {
	eng  *engine.Engine
	cfg  config.RemoteConfig
	path string
	// pathFn follows the live pairlink data plane. A phone that upgrades from
	// relay to direct must not keep advertising the snapshot taken at dial.
	pathFn    func() string
	sessionID string
	deviceFP  string
	devices   *store.Store

	sendMu sync.Mutex
	send   func([]byte) error

	mu              sync.Mutex
	cancel          context.CancelFunc
	watching        string
	watchID         string
	watchGeneration uint64
	watchView       *watchViewLease
	watchViewTTL    time.Duration
	watchWG         sync.WaitGroup
	stage           *Staging
	// allow is nil for callers that are not a product install. Production
	// sets it from the host. work is false when a FOFA install is signed out;
	// models is false when that install cannot change providers.
	allow func() (work bool, models bool)

	linkContext context.Context
	search      *search.Service
	searchWork  threadSearchWork

	hostUpdateAccess func() (*update.HostService, string, bool)
	hostUpdateRelay  func() bool
	hostUpdateTrial  func() HostUpdateTrial
	hostCheckCancel  context.CancelFunc
	hostCheckClosed  bool
	hostCheckWG      sync.WaitGroup

	sideChatMu     sync.Mutex
	sideChat       *sideChatJob
	sideChatClosed bool
	sideChatWG     sync.WaitGroup

	translationMu     sync.Mutex
	translationID     string
	translationCancel context.CancelFunc
	translationClosed bool
	translationWG     sync.WaitGroup

	catalogMu     sync.Mutex
	catalogCancel context.CancelFunc
	catalogClosed bool
	catalogWG     sync.WaitGroup
	audioMu       sync.Mutex
	audioClosed   bool
	audioWG       sync.WaitGroup
	audioJob      *audioJob
	audioSeen     map[string]time.Time
	panelMu       sync.Mutex
	panelClosed   bool
	panelTransfer *panelTransfer
	graphMu       sync.Mutex
	graphClosed   bool
	graphTransfer *graphTransfer
}

func newLinkPump(eng *engine.Engine, cfg config.RemoteConfig, l *client.Link) *LinkPump {
	p := &LinkPump{
		eng:          eng,
		cfg:          cfg,
		path:         l.Path(),
		pathFn:       l.Path,
		sessionID:    l.SessionID(),
		deviceFP:     crypto.Fingerprint(l.PeerPub),
		send:         l.Send,
		stage:        NewStaging(),
		watchViewTTL: phoneWatchViewTTL,
	}
	if eng != nil {
		p.devices = eng.Store()
	}
	// Last-seen updates on the socket, not on hello. A phone that
	// has not upgraded yet still moves the clock.
	p.touchDevice("")
	return p
}

func (p *LinkPump) currentPath() string {
	if p.pathFn != nil {
		if path := p.pathFn(); path != "" {
			return path
		}
	}
	return p.path
}

func (p *LinkPump) Close() {
	p.stopThreadSearch()
	p.stopSideChat()
	p.stopHostUpdateCheck()
	p.stopTaskPanels()
	p.stopGraphTransfer()
	p.stopSelectionTranslation()
	p.stopAudio()
	p.stopCatalogRefresh()
	p.stopWatch()
}

func (p *LinkPump) reply(resp Response) {
	_ = p.writeReply(resp)
}

func (p *LinkPump) writeReply(resp Response) error {
	resp = withHost(resp, p.cfg)
	raw, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return p.sendRaw(raw)
}

func (p *LinkPump) sendRaw(raw []byte) error {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	return p.send(raw)
}

// Dispatch handles one inbound pairlink payload.
func (p *LinkPump) Dispatch(msg []byte) {
	var req Request
	if err := json.Unmarshal(msg, &req); err != nil {
		p.reply(fail("", p.currentPath(), p.sessionID, "bad_request", "not json"))
		return
	}
	if p.hostUpdateTrial != nil && p.hostUpdateTrial() != nil {
		switch strings.TrimSpace(req.Op) {
		case OpHello, OpMeta, OpHostUpdateStatus, OpSideChatCancel:
		default:
			p.reply(fail(req.ID, p.currentPath(), p.sessionID, "restoring", "host update verification is in progress"))
			return
		}
	}
	if !p.permit(req) {
		return
	}
	switch strings.TrimSpace(req.Op) {
	case OpMeta:
		p.reply(p.withHostUpdateMeta(HandleWith(p.eng, p.cfg, p.stage, req, p.currentPath(), p.sessionID)))
	case OpHostUpdateCheck, OpHostUpdateStart, OpHostUpdateStatus:
		p.dispatchHostUpdate(req)
	case OpGraph, OpGraphCancel:
		p.dispatchGraph(req)
	case OpTaskPanels, OpTaskPanelRead, OpTaskPanelCancel, OpTaskPanelClose:
		p.dispatchTaskPanels(req)
	case OpSearchThreads:
		p.startThreadSearch(req)
	case OpWatch:
		p.reply(p.startWatch(req))
	case OpWatchVisibility:
		p.reply(p.updateWatchVisibility(req))
	case OpUnwatch:
		p.stopWatch()
		p.reply(okBase(req.ID, p.currentPath(), p.sessionID))
	case OpHello:
		p.touchDevice(req.Text)
		p.reply(okBase(req.ID, p.currentPath(), p.sessionID))
	case OpSideChat, OpSideChatCancel:
		p.dispatchSideChat(req, len(msg))
	case OpTranslateSelection:
		p.startSelectionTranslation(req)
	case OpCancelTranslation:
		p.cancelSelectionTranslation(req)
	case OpRefreshCatalog, OpRefreshCapabilities:
		p.startCatalogRefresh(req)
	case OpAudioTranscribe, OpAudioSpeech, OpAudioChunk, OpAudioCancel:
		p.dispatchAudio(req)
	case OpPut:
		if req.Purpose == "audio" {
			p.dispatchAudio(req)
		} else if req.Purpose != "" {
			p.reply(fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "unknown upload purpose"))
		} else {
			p.reply(HandleWith(p.eng, p.cfg, p.stage, req, p.currentPath(), p.sessionID))
		}
	default:
		p.reply(HandleWith(p.eng, p.cfg, p.stage, req, p.currentPath(), p.sessionID))
	}
}

func (p *LinkPump) permit(req Request) bool {
	if p == nil || p.allow == nil {
		return true
	}
	work, models := p.allow()
	switch strings.TrimSpace(req.Op) {
	case OpTune, OpRefreshCatalog:
		if !models {
			p.reply(fail(req.ID, p.currentPath(), p.sessionID, "custom_models_disabled", "Model settings cannot be changed in this mode."))
			return false
		}
	case OpGraphExtract, OpGraphEnrich, OpTranslateSelection, OpSideChat, OpSideChatHistory, OpStart, OpPlanningInput, OpFollowupSelection, OpSend, OpEditInput, OpRetryFailed, OpDeliver, OpSteer, OpContinue, OpRunNow, OpResumeGoal, OpPreempt, OpFollowupSteer, OpHostUpdateStart:
		if !work {
			p.reply(fail(req.ID, p.currentPath(), p.sessionID, "login_required", "Sign in before using this install."))
			return false
		}
	}
	return true
}

func (p *LinkPump) touchDevice(label string) {
	if p == nil || p.devices == nil || p.deviceFP == "" {
		return
	}
	_ = p.devices.TouchRemoteDevice(p.deviceFP, label)
}

func (p *LinkPump) startWatch(req Request) Response {
	tid := strings.TrimSpace(req.ThreadID)
	if tid == "" {
		return fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "thread_id required")
	}
	var detail *ThreadDetail
	if req.IncludeDetail {
		var err error
		detail, err = openDetail(p.eng, tid, p.cfg)
		if err != nil {
			return mapErr(req.ID, p.currentPath(), p.sessionID, err)
		}
	} else if _, err := p.eng.Store().GetThread(tid); err != nil {
		return mapErr(req.ID, p.currentPath(), p.sessionID, err)
	}
	p.stopWatch()
	ctx, cancel := context.WithCancel(context.Background())
	sub := p.eng.Subscribe(tid)
	p.mu.Lock()
	p.cancel = cancel
	p.watching = tid
	p.watchGeneration++
	watchID := strconv.FormatUint(p.watchGeneration, 10)
	p.watchID = watchID
	p.mu.Unlock()
	accepted := false
	defer func() {
		if accepted {
			return
		}
		cancel()
		sub.Close()
		p.finishWatch(watchID)
	}()
	history, hasMore, err := readWatchHistory(p, tid, req.Since)
	if err != nil {
		return fail(req.ID, p.currentPath(), p.sessionID, "", fmtErr(err))
	}
	highest := watchHighest(req.Since, history, hasMore, p.eng.Store(), tid)
	var goalVerification engine.GoalVerificationWatch
	resp := p.readySnapshot(ctx, req.ID, tid, history, hasMore, highest, &goalVerification)
	resp.WatchID = watchID
	if detail != nil {
		resp = packWatchDetail(resp, detail)
		if !resp.OK {
			return resp
		}
	}
	if req.CompactHistory && req.Since == 0 {
		resp = p.compactReadyHistory(resp)
	}
	if resp.OK {
		resp = attachRunningRoster(p.eng.Store(), resp, p.cfg)
	}
	p.watchWG.Add(1)
	go func() {
		defer p.watchWG.Done()
		defer p.finishWatch(watchID)
		defer sub.Close()
		p.watchLoop(ctx, sub, tid, highest, &goalVerification)
	}()
	accepted = true
	return resp
}

func (p *LinkPump) stopWatch() {
	p.mu.Lock()
	p.clearWatchLocked()
	p.mu.Unlock()
	p.watchWG.Wait()
}

func (p *LinkPump) finishWatch(watchID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watchID == watchID {
		p.clearWatchLocked()
	}
}

func (p *LinkPump) clearWatchLocked() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel = nil
	p.watching = ""
	p.watchID = ""
	p.releaseTranscriptView()
}

func (p *LinkPump) runWatch(ctx context.Context, sub *engine.Subscription, threadID string, since int64) {
	defer sub.Close()
	history, hasMore, err := p.loadHistory(ctx, threadID, since)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		p.reply(fail("", p.currentPath(), p.sessionID, "", fmtErr(err)))
		return
	}
	if ctx.Err() != nil {
		return
	}
	highest := watchHighest(since, history, hasMore, p.eng.Store(), threadID)
	var goalVerification engine.GoalVerificationWatch
	p.reply(p.readySnapshot(ctx, "", threadID, history, hasMore, highest, &goalVerification))
	p.watchLoop(ctx, sub, threadID, highest, &goalVerification)
}

func (p *LinkPump) readySnapshot(ctx context.Context, id, threadID string, history []store.Event, hasMore bool, highest int64, goalVerification *engine.GoalVerificationWatch) Response {
	packed := packLogEvents(id, p.currentPath(), p.sessionID, threadID, history, hasMore, p.cfg)
	packed.Op = OpReady
	packed.Seq = highest
	packed.Status = watchStatus(p.eng, threadID, p.cfg)
	progress := goalVerification.Refresh(ctx, p.eng, threadID, highest)
	packed.Status.GoalVerificationUpdate = &progress
	if !packed.Status.Running {
		packed.Status.RetryableTurnID = p.eng.RetryableFailureID(threadID, nil)
	}
	return packed
}

func watchHighest(since int64, history []store.Event, hasMore bool, st *store.Store, threadID string) int64 {
	highest := since
	for _, ev := range history {
		if ev.Seq > highest {
			highest = ev.Seq
		}
	}
	if highest > since || !hasMore || st == nil {
		return highest
	}
	tail, _, err := st.ListTailEvents(threadID, 0, 1)
	if err != nil || len(tail) == 0 {
		return highest
	}
	if tail[len(tail)-1].Seq > highest {
		return tail[len(tail)-1].Seq
	}
	return highest
}

func (p *LinkPump) watchLoop(ctx context.Context, sub *engine.Subscription, threadID string, highest int64, goalVerification *engine.GoalVerificationWatch) {
	ticker := time.NewTicker(lagCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			if watchLagged(sub) {
				p.reply(Response{
					V:         ProtocolV,
					OK:        true,
					Op:        OpLagged,
					Path:      p.currentPath(),
					SessionID: p.sessionID,
					ThreadID:  threadID,
					Seq:       highest,
				})
				_, _ = p.catchUp(ctx, threadID, &highest, goalVerification)
			}
		case ev, ok := <-sub.C:
			if !ok {
				return
			}
			if ev.Seq > 0 && ev.Seq <= highest {
				continue
			}
			if !p.pushEvent(ctx, threadID, ev, goalVerification) {
				continue
			}
			if ev.Seq > highest {
				highest = ev.Seq
			}
		}
	}
}

func (p *LinkPump) loadHistory(ctx context.Context, threadID string, since int64) ([]store.Event, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return p.watchHistory(threadID, since)
}

func (p *LinkPump) catchUp(ctx context.Context, threadID string, highest *int64, goalVerification *engine.GoalVerificationWatch) (bool, error) {
	history, hasMore, err := p.loadHistory(ctx, threadID, *highest)
	if err != nil {
		return false, err
	}
	for _, ev := range history {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if !p.pushEvent(ctx, threadID, ev, goalVerification) {
			continue
		}
		if ev.Seq > *highest {
			*highest = ev.Seq
		}
	}
	return hasMore, nil
}

// First open (since 0) is a live-edge page, not the whole last turn.
// Replaying from seq 0 paints the oldest user message
// on a phone that cannot scroll the rest in time. Pull-up uses log.
func (p *LinkPump) watchHistory(threadID string, since int64) ([]store.Event, bool, error) {
	if since > 0 {
		events, err := p.eng.Store().ListClientEvents(threadID, since, 0)
		return events, false, err
	}
	return lastTurnWindow(p.eng.Store(), threadID, watchOpenEvents(p.cfg))
}

func (p *LinkPump) pushEvent(ctx context.Context, threadID string, ev store.Event, goalVerification *engine.GoalVerificationWatch) bool {
	if !shouldPush(ev.Kind) {
		return ev.Seq > 0
	}
	if p.eng.RewoundLiveEvent(ev) {
		return false
	}
	var st *WatchStatus
	progress, changed := goalVerification.After(ctx, p.eng, ev)
	if carriesWatchStatus(ev.Kind) {
		st = watchStatus(p.eng, threadID, p.cfg)
		if !st.Running && ev.Kind == "error" {
			st.RetryableTurnID = p.eng.RetryableFailureID(threadID, &ev)
		}
	} else if changed {
		// Verification can change on a tool frame. Leave queued drafts on
		// the existing followup and lifecycle paths so they cannot crowd out
		// this result in the sealed frame.
		st = watchRuntimeStatus(p.eng, threadID, p.cfg)
	} else if ev.Kind == engine.KindUser || ev.Kind == engine.KindResumed || ev.Kind == engine.KindRestartResumed {
		// A graph replay begins with its caption rather than a manager turn.
		if mode := p.eng.ActiveGraphReplayMode(threadID, ev.TurnID); mode != "" {
			st = &WatchStatus{Running: true, TurnID: ev.TurnID, GraphReplayMode: mode}
		}
	}
	if changed {
		st.GoalVerificationUpdate = &progress
	}
	raw, ok := encodeEventPushStatus(p.currentPath(), p.sessionID, threadID, ev, p.cfg, st)
	if !ok {
		return ev.Seq > 0
	}
	_ = p.sendRaw(raw)
	return true
}

func carriesWatchStatus(kind string) bool {
	switch kind {
	case "turn", "done", "error", "image_generation",
		"schedule", "schedule_fired", "schedule_skipped", "schedule_cancelled",
		"goal", "goal_progress", "goal_complete", "goal_blocked", "goal_capped", "goal_idle",
		"goal_resumed", "goal_continued", "goal_edited":
		return true
	default:
		return false
	}
}
