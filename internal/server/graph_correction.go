package server

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/gin-gonic/gin"
)

const graphCorrectionBodyLimit = 32 << 10

func (s *Server) correctThreadGraph(c *gin.Context) {
	th, ok := s.thread(c)
	if !ok {
		return
	}

	var in struct {
		graph.Correction
		DataGeneration *int64 `json:"data_generation"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, graphCorrectionBodyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil || in.DataGeneration == nil || *in.DataGeneration < 0 {
		badRequest(c, "invalid work records correction")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		badRequest(c, "send one work records correction")
		return
	}

	result, err := s.engine.ApplyGraphCorrection(c.Request.Context(), th.ID, in.Correction, *in.DataGeneration)
	if err != nil {
		s.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
