package server

import (
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/gin-gonic/gin"
)

var errCatalogUnchanged = errors.New("model catalog unchanged")

type catalogDiscovery struct {
	before  config.Provider
	catalog provider.Catalog
	err     error
}

// refreshModelCatalogs owns the merge into the latest settings. Discovery runs
// without the config lock, so a user can disable or edit a stalled endpoint.
func (s *Server) refreshModelCatalogs(c *gin.Context) {
	if s.rejectCustomModels(c) {
		return
	}
	ctx := c.Request.Context()
	cfg := s.engine.Config().Snapshot()
	pool := s.engine.Providers()
	results := make(map[string]catalogDiscovery)
	for _, row := range cfg.Models.Providers {
		if !row.Listed() || !row.EndpointReady() {
			continue
		}
		catalog, err := pool.Discover(ctx, row)
		if ctx.Err() != nil {
			return
		}
		results[row.ID] = catalogDiscovery{before: row, catalog: catalog, err: err}
	}
	if len(results) == 0 {
		c.Status(http.StatusNoContent)
		return
	}
	if s.rejectCustomModels(c) {
		return
	}
	// Discovery failures refuse the whole refresh. Successful snapshots stay
	// unapplied so a client never sees a partially updated personal catalog.
	err := s.engine.UpdateConfig(func(latest *config.Config) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if latest.Product.Resolved() != cfg.Product.Resolved() {
			return errCatalogUnchanged
		}
		changed := false
		for i := range latest.Models.Providers {
			row := &latest.Models.Providers[i]
			result, ok := results[row.ID]
			if !ok || !result.matches(*row) {
				continue
			}
			if result.err != nil {
				return result.err
			}
			changed = result.apply(row) || changed
		}
		if !changed {
			return errCatalogUnchanged
		}
		return nil
	})
	if err != nil && !errors.Is(err, errCatalogUnchanged) {
		s.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (r catalogDiscovery) matches(row config.Provider) bool {
	return row.Listed() && row.BaseURL == r.before.BaseURL && row.APIKey == r.before.APIKey &&
		row.APIMode == r.before.APIMode &&
		row.Model == r.before.Model && slices.Equal(row.Catalog, r.before.Catalog) &&
		maps.EqualFunc(row.ModelReasoningEfforts, r.before.ModelReasoningEfforts, slices.Equal[[]string]) &&
		maps.Equal(row.ModelContext, r.before.ModelContext)
}

func (r catalogDiscovery) apply(row *config.Provider) bool {
	model := row.Model
	if model == "" && len(r.catalog.Names) > 0 {
		model = r.catalog.Names[0]
	}
	windows := maps.Clone(row.ModelContext)
	if windows == nil && len(r.catalog.Windows) > 0 {
		windows = make(map[string]int, len(r.catalog.Windows))
	}
	maps.Copy(windows, r.catalog.Windows)
	if model == row.Model && slices.Equal(row.Catalog, r.catalog.Names) && maps.Equal(row.ModelContext, windows) &&
		maps.EqualFunc(row.ModelReasoningEfforts, r.catalog.ReasoningEfforts, slices.Equal[[]string]) {
		return false
	}
	row.Model, row.Catalog, row.ModelContext = model, r.catalog.Names, windows
	row.ModelReasoningEfforts = r.catalog.ReasoningEfforts
	return true
}
