package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/gin-gonic/gin"
)

// Local-only, never sent to the realtime provider. Retain neither arguments
// nor results. A call ID is spent even when execution fails or is cancelled.
type voiceSessions struct {
	sync.Mutex
	active map[string]*voiceSession
}

type voiceSession struct {
	model, thread, project string
	tools                  []engine.VoiceTool
	expires                time.Time
	used                   map[string]bool
	cancel                 context.CancelFunc
}

func (r *voiceSessions) open(model, thread, project string, defs []engine.VoiceTool) string {
	r.Lock()
	defer r.Unlock()
	if r.active == nil {
		r.active = make(map[string]*voiceSession)
	}
	for key, v := range r.active {
		if time.Now().After(v.expires) {
			if v.cancel != nil {
				v.cancel()
			}
			delete(r.active, key)
		}
	}
	if len(r.active) >= 32 {
		return ""
	}
	key := rand.Text()
	r.active[key] = &voiceSession{model: model, thread: thread, project: project, tools: defs, expires: time.Now().Add(30 * time.Minute), used: make(map[string]bool)}
	return key
}

type voiceRequest struct {
	Session string `json:"tool_session"`
	Thread  string `json:"thread_id"`
	ID      string `json:"call_id"`
	Name    string `json:"name"`
	Args    string `json:"arguments"`
}

var voiceID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

func (r *voiceSessions) claim(req voiceRequest, cancel context.CancelFunc) (*voiceSession, engine.VoiceTool) {
	r.Lock()
	defer r.Unlock()
	v := r.active[req.Session]
	if v == nil || !time.Now().Before(v.expires) || v.cancel != nil ||
		req.Thread == "" || (v.thread != "" && v.thread != req.Thread) ||
		!voiceID.MatchString(req.ID) || v.used[req.ID] || len(v.used) >= 256 {
		return nil, engine.VoiceTool{}
	}
	for _, def := range v.tools {
		if def.Name == req.Name {
			v.thread = req.Thread
			v.used[req.ID] = true
			v.cancel = cancel
			return v, def
		}
	}
	return nil, engine.VoiceTool{}
}

func decodeVoice(c *gin.Context, body any) bool {
	c.Header("Cache-Control", "no-store")
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32768))
	dec.DisallowUnknownFields()
	if c.ContentType() != "application/json" || dec.Decode(body) != nil || dec.Decode(new(any)) != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_call_request"})
		return false
	}
	return true
}

func (s *Server) closeVoiceTools(c *gin.Context) {
	var req struct {
		Session string `json:"tool_session"`
	}
	if !decodeVoice(c, &req) {
		return
	}
	r := &s.voiceCalls
	r.Lock()
	if v := r.active[req.Session]; v != nil && v.cancel != nil {
		v.cancel()
	}
	delete(r.active, req.Session)
	r.Unlock()
	c.JSON(http.StatusOK, gin.H{"closed": true})
}

func (s *Server) invokeVoiceTool(c *gin.Context) {
	var req voiceRequest
	if !decodeVoice(c, &req) || s.rejectSignedOut(c) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	r := &s.voiceCalls
	v, def := r.claim(req, cancel)
	if v == nil {
		c.JSON(http.StatusForbidden, gin.H{"code": "call_tool_unavailable"})
		return
	}
	defer func() { r.Lock(); v.cancel = nil; r.Unlock() }()
	result, err := s.engine.InvokeVoiceTool(ctx, v.model, req.Thread, v.project, def, req.Args)
	if errors.Is(err, engine.ErrVoiceTool) {
		c.JSON(http.StatusForbidden, gin.H{"code": "call_tool_unavailable"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"code": "call_tool_failed"})
		return
	}
	result = strings.ToValidUTF8(result, "�")
	if len(result) > 8192 {
		result = strings.ToValidUTF8(result[:8160], "") + "\n[truncated]"
	}
	c.JSON(http.StatusOK, gin.H{"output": result})
}
