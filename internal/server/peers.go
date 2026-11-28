package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
	"github.com/LubyRuffy/eino-swarm/internal/peerresource"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) SetPeers(service *desktoppair.Service, files *peerfiles.Service, resources *peerresource.Service, drafts remote.PeerDraftHandler) {
	s.peers, s.peerFiles, s.peerResources, s.peerDrafts = service, files, resources, drafts
}

func (s *Server) registerPeers(api *gin.RouterGroup) {
	api.GET("/peers", s.getPeers)
	api.PUT("/peers/settings", s.setPeers)
	api.GET("/peers/inbox", s.getPeerInbox)
	api.GET("/peers/drafts", s.getPeerDrafts)
	api.POST("/peers/drafts/:id/approve", s.approvePeerDraft)
	api.GET("/peers/inbox/file", s.getPeerInboxFile)
	api.POST("/peers/:device/command", s.peerCommand)
	api.GET("/peers/:device/file", s.downloadPeerFile)
	api.POST("/peers/:device/file", s.uploadPeerFiles)
}

func (s *Server) getPeers(c *gin.Context) {
	if s.peers == nil {
		c.JSON(http.StatusOK, desktoppair.Status{State: "unsupported", Devices: []desktoppair.Device{}})
		return
	}
	status, err := s.peers.Status(c.Request.Context())
	if err != nil {
		writePeerError(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (s *Server) setPeers(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodePeerBody(c, &body, 1024) {
		return
	}
	if body.Enabled == nil {
		writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "enabled is required"})
		return
	}
	if s.peers == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return
	}
	if err := s.peers.SetEnabled(*body.Enabled); err != nil {
		writePeerError(c, err)
		return
	}
	s.getPeers(c)
}

func decodePeerBody(c *gin.Context, out any, budget int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, budget))
	dec.DisallowUnknownFields()
	var trailing any
	if err := dec.Decode(out); err != nil || dec.Decode(&trailing) != io.EOF {
		writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "Invalid desktop collaboration request"})
		return false
	}
	return true
}

func (s *Server) peerCommand(c *gin.Context) {
	var request struct {
		Op        string          `json:"op"`
		Payload   json.RawMessage `json:"payload"`
		Confirmed bool            `json:"confirmed,omitempty"`
	}
	if !decodePeerBody(c, &request, 48<<10) {
		return
	}
	switch request.Op {
	case "projects", "tasks", "history", "files", "message", "delegation":
	case "delegate":
		if !request.Confirmed {
			writePeerError(c, &desktoppair.Error{Kind: "confirmation_required", Message: "Review and confirm the task before sending"})
			return
		}
	default:
		writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "Unknown desktop collaboration operation"})
		return
	}
	if len(request.Payload) == 0 {
		request.Payload = json.RawMessage("{}")
	}
	session := s.openPeer(c)
	if session == nil {
		return
	}
	defer session.Close()
	var reply json.RawMessage
	if err := session.Call(c.Request.Context(), request.Op, request.Payload, &reply); err != nil {
		writePeerError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", reply)
}

func (s *Server) openPeer(c *gin.Context) *desktoppair.Session {
	if s.peers == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return nil
	}
	session, err := s.peers.Open(c.Request.Context(), c.Param("device"))
	if err != nil {
		writePeerError(c, err)
		return nil
	}
	return session
}

func (s *Server) getPeerInbox(c *gin.Context) {
	if s.peerFiles == nil || s.peerResources == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return
	}
	page, err := s.peerFiles.List(peerfiles.Ref{Scope: "inbox", Cursor: c.Query("cursor")})
	if err != nil {
		writePeerError(c, err)
		return
	}
	inbox, err := s.peerResources.Inbox(c.Request.Context())
	if err != nil {
		writePeerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"files": page.Files, "next_cursor": page.Next, "messages": inbox})
}

func (s *Server) getPeerInboxFile(c *gin.Context) {
	if s.peerFiles == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return
	}
	name := c.Query("path")
	file, err := s.peerFiles.Open(peerfiles.Ref{Scope: "inbox", Path: name})
	if err != nil {
		writePeerError(c, err)
		return
	}
	defer file.Close()
	servePeerFile(c, file, peerfiles.InboxName(name))
}

func (s *Server) downloadPeerFile(c *gin.Context) {
	session := s.openPeer(c)
	if session == nil {
		return
	}
	defer session.Close()
	file, err := os.CreateTemp("", "zwai-peer-fetch-*")
	if err != nil {
		writePeerError(c, err)
		return
	}
	defer cleanupPeerFile(file)
	ref := peerfiles.Ref{Scope: c.Query("scope"), ProjectID: c.Query("project_id"), ThreadID: c.Query("thread_id"), Path: c.Query("path")}
	transfer, err := peerfiles.Fetch(c.Request.Context(), session, ref, file)
	if err != nil {
		writePeerError(c, err)
		return
	}
	servePeerFile(c, file, transfer.Name)
}

func servePeerFile(c *gin.Context, file *os.File, name string) {
	info, err := file.Stat()
	if err != nil {
		writePeerError(c, err)
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("Cache-Control", "no-store")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file)
}

type peerUpload struct {
	file *os.File
	spec peerfiles.Transfer
}

func (s *Server) uploadPeerFiles(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, peerfiles.MaxBatchBytes+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "Select files to send"})
		return
	}
	var batch []peerUpload
	defer func() {
		for _, item := range batch {
			cleanupPeerFile(item.file)
		}
	}()
	var total int64
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || part.FormName() != "files" || part.FileName() == "" || len(batch) >= peerfiles.MaxBatchFiles {
			writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "Select up to eight files"})
			return
		}
		file, err := os.CreateTemp("", "zwai-peer-send-*")
		if err != nil {
			writePeerError(c, err)
			return
		}
		size, digest, err := peerfiles.Digest(c.Request.Context(), file, part, peerfiles.MaxBatchBytes-total)
		// Closing an oversized part drains it. Only close after a successful read.
		if err == nil {
			err = part.Close()
		}
		if err != nil {
			cleanupPeerFile(file)
			writePeerError(c, err)
			return
		}
		total += size
		batch = append(batch, peerUpload{file: file, spec: peerfiles.Transfer{Name: filepath.Base(part.FileName()), Size: size, SHA256: digest}})
	}
	if len(batch) == 0 {
		writePeerError(c, &desktoppair.Error{Kind: "bad_request", Message: "Select files to send"})
		return
	}
	session := s.openPeer(c)
	if session == nil {
		return
	}
	defer session.Close()
	result := make([]peerfiles.Transfer, 0, len(batch))
	for _, item := range batch {
		sent, err := peerfiles.Push(c.Request.Context(), session, item.spec, item.file)
		if err != nil {
			writePeerError(c, err)
			return
		}
		result = append(result, sent)
	}
	c.JSON(http.StatusOK, gin.H{"files": result})
}

func cleanupPeerFile(file *os.File) {
	_ = file.Close()
	_ = os.Remove(file.Name())
}

func writePeerError(c *gin.Context, err error) {
	code := desktoppair.Code(err)
	message := "Desktop collaboration could not be completed"
	var safe *desktoppair.Error
	if errors.As(err, &safe) {
		message = safe.Message
	} else if errors.Is(err, store.ErrNotFound) {
		code, message = "not_found", "The requested resource is unavailable"
	}
	status := http.StatusServiceUnavailable
	switch code {
	case "bad_request", "confirmation_required":
		status = http.StatusBadRequest
	case "not_found", "unsupported":
		status = http.StatusNotFound
	case "denied", "sign_in_required":
		status = http.StatusForbidden
	case "too_large":
		status = http.StatusRequestEntityTooLarge
	case "offline", "connecting", "disabled", "conflict", "authority_changed", "restoring":
		status = http.StatusConflict
	case "timeout":
		status = http.StatusGatewayTimeout
	}
	c.JSON(status, gin.H{"code": code, "error": message})
}

func PublicPeerResourceError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, peerresource.ErrBadRequest), errors.Is(err, store.ErrPeerDraftInvalid), errors.Is(err, engine.ErrPeerAttachment):
		return &desktoppair.Error{Kind: "bad_request", Message: "Invalid project or task request"}
	case errors.Is(err, store.ErrNotFound):
		return &desktoppair.Error{Kind: "not_found", Message: "The requested project or task is unavailable"}
	case errors.Is(err, engine.ErrRestoring), errors.Is(err, engine.ErrRestarting):
		return &desktoppair.Error{Kind: "restoring", Message: "The receiving desktop is preparing or restoring"}
	case errors.Is(err, store.ErrPeerConflict):
		return &desktoppair.Error{Kind: "conflict", Message: "This operation ID was already used"}
	default:
		return fmt.Errorf("peer resource: %w", err)
	}
}

func (s *Server) getPeerDrafts(c *gin.Context) {
	if s.peerDrafts == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return
	}
	page, err := s.peerDrafts(c.Request.Context(), remote.Request{Op: remote.OpPeerDrafts, ThreadID: c.Query("thread_id"), PeerDraftsAfter: c.Query("after")})
	if err != nil {
		writePeerError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (s *Server) approvePeerDraft(c *gin.Context) {
	if s.peerDrafts == nil {
		writePeerError(c, &desktoppair.Error{Kind: "unsupported", Message: "Desktop collaboration is unavailable"})
		return
	}
	var approval struct {
		ThreadID  string `json:"thread_id"`
		Confirmed bool   `json:"confirmed"`
	}
	if !decodePeerBody(c, &approval, 1024) {
		return
	}
	page, err := s.peerDrafts(c.Request.Context(), remote.Request{
		Op: remote.OpPeerApprove, PeerDraftID: c.Param("id"), ThreadID: approval.ThreadID, PeerConfirmed: approval.Confirmed,
	})
	if err != nil {
		writePeerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"peer_draft_id": c.Param("id"), "peer_receipt": page.Receipt})
}
