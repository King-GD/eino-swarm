package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/conversationdoc"
	"github.com/gin-gonic/gin"
)

func (s *Server) registerConversationExport(api *gin.RouterGroup) {
	local := api.Group("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		host := (&url.URL{Host: c.Request.Host}).Hostname()
		if !isLoopbackHostname(host) || !sameOrigin(c.Request) || !remoteIsLoopback(c.Request) || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	})
	local.GET("/threads/:id/export", s.previewConversation)
	local.POST("/threads/:id/export", s.exportConversation)
	local.GET("/conversation-shares", s.listConversationShares)
	local.POST("/threads/:id/shares", s.shareConversation)
	local.DELETE("/conversation-shares/:share", s.revokeConversationShare)
}

func (s *Server) previewConversation(c *gin.Context) {
	id := c.Param("id")
	doc, err := s.engine.ConversationExport(c.Request.Context(), id)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"title": doc.Title, "messages": doc.Messages, "revision": doc.Revision(id)})
}

var documentFieldName = regexp.MustCompile(`^[a-z_]+$`)

// encoding/json accepts case aliases, repeated fields and null for integers
// (silently selecting message zero). These are never unambiguous consent.
// The typed decoder has already verified the shape and JSON syntax.
func documentFields(raw []byte, required []string) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, _ := d.Token(); start != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		key, _ := d.Token()
		name := key.(string)
		var value json.RawMessage
		if seen[name] || !documentFieldName.MatchString(name) || d.Decode(&value) != nil || bytes.Equal(value, []byte("null")) {
			return false
		}
		// The only array in these flat requests is an array of integers.
		if name == "indices" && bytes.Contains(value, []byte("null")) {
			return false
		}
		seen[name] = true
	}
	for _, name := range required {
		if !seen[name] {
			return false
		}
	}
	return true
}

func decodeDocumentRequest(c *gin.Context, dst any, required ...string) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10))
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err != nil || c.ContentType() != "application/json" || !utf8.Valid(raw) || decoder.Decode(dst) != nil || decoder.Decode(new(any)) != io.EOF || !documentFields(raw, required) {
		badRequest(c, "expected one conversation document request")
		return false
	}
	return true
}

func (s *Server) selectedConversation(c *gin.Context, pick conversationdoc.Selection) (conversationdoc.Document, error) {
	id := c.Param("id")
	doc, err := s.engine.ConversationExport(c.Request.Context(), id)
	if err != nil {
		return conversationdoc.Document{}, err
	}
	return doc.Select(id, pick)
}

func (s *Server) exportConversation(c *gin.Context) {
	var in struct {
		conversationdoc.Selection
		Format string `json:"format"`
		Locale string `json:"locale"`
	}
	if !decodeDocumentRequest(c, &in) {
		return
	}
	if (in.Format != "markdown" && in.Format != "pdf") || (in.Locale != config.LocaleEn && in.Locale != config.LocaleZh) {
		badRequest(c, "unsupported conversation format or language")
		return
	}
	doc, err := s.selectedConversation(c, in.Selection)
	if err != nil {
		s.fail(c, err)
		return
	}
	zh := in.Locale == config.LocaleZh
	if in.Format == "markdown" {
		c.Header("Content-Disposition", `attachment; filename="conversation.md"`)
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", doc.Markdown(zh))
		return
	}
	// Font parsing and pagination are local work; bound their peak memory
	// across simultaneously open desktop windows.
	select {
	case s.pdfExports <- struct{}{}:
		defer func() { <-s.pdfExports }()
	case <-c.Request.Context().Done():
		return
	}
	pdf, err := doc.PDF(c.Request.Context(), zh)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="conversation.pdf"`)
	c.Data(http.StatusOK, "application/pdf", pdf)
}
