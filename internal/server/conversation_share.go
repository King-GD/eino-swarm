package server

import (
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/gin-gonic/gin"
)

func (s *Server) listConversationShares(c *gin.Context) {
	list, err := remote.ConversationShares(c.Request.Context(), s.engine.Config())
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, list)
}

func (s *Server) shareConversation(c *gin.Context) {
	var in struct {
		conversationdoc.Selection
		Account   string `json:"account"`
		Confirmed bool   `json:"confirmed"`
		Days      int    `json:"expires_in_days"`
	}
	if !decodeDocumentRequest(c, &in, "hide_title") {
		return
	}
	if !in.Confirmed {
		s.fail(c, remote.ErrShareRequest)
		return
	}
	doc, err := s.selectedConversation(c, in.Selection)
	if err != nil {
		s.fail(c, err)
		return
	}
	link, err := remote.ShareConversation(c.Request.Context(), s.engine.Config(), in.Account, in.Days, in.Confirmed, doc)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, link)
}

func (s *Server) revokeConversationShare(c *gin.Context) {
	var in struct {
		Account string `json:"account"`
	}
	if !decodeDocumentRequest(c, &in) {
		return
	}
	if err := remote.RevokeConversationShare(c.Request.Context(), s.engine.Config(), in.Account, c.Param("share")); err != nil {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
