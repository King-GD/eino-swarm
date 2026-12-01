package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/gin-gonic/gin"
)

func (s *Server) getSearch(c *gin.Context) {
	if s.search == nil {
		c.JSON(http.StatusOK, search.Result{Query: strings.TrimSpace(c.Query("q")), Hits: []search.Hit{}})
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	var sourceID string
	if threadID := c.Query("thread_id"); threadID != "" {
		thread, err := s.engine.Store().GetThread(threadID)
		if err != nil {
			s.fail(c, err)
			return
		}
		sourceID = thread.ProviderID
	}
	res, err := s.search.SearchFromConversation(c.Request.Context(), c.Query("q"), limit, sourceID)
	if err != nil {
		s.fail(c, err)
		return
	}
	if res.Hits == nil {
		res.Hits = []search.Hit{}
	}
	c.JSON(http.StatusOK, res)
}
