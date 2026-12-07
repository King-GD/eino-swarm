package engine

import (
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

// A draft sometimes selects the exact original event and leaves out its
// quote. Offer that event in full to the relation reviewer when it is short
// and complete. Keep an explicit quote or locator and let validation check it.
func (s graphSemanticSource) completeShortFactCitations(p *graphSemanticProposal) {
	const maxWholeEvidenceBytes = 320
	if s.turnID == "" {
		return
	}
	for i := range p.Facts {
		fact := &p.Facts[i]
		if fact.skip || fact.ID != "" || fact.Version != 0 || fact.Target != nil || (fact.Status != "" && fact.Status != graph.LinkCurrent) {
			continue
		}
		for j, citation := range fact.Citations {
			if citation.SourceRef <= 0 || citation.Quote != "" || citation.Passage != "" {
				continue
			}
			source := slices.IndexFunc(s.Evidence, func(event graphSemanticPassage) bool {
				return event.Seq == citation.SourceRef && event.turnID == s.turnID && event.whole && event.start == 0 &&
					!event.Failed && graphReviewPrimaryEvent(event)
			})
			if source < 0 {
				continue
			}
			body := s.Evidence[source].Text
			if len(body) <= maxWholeEvidenceBytes && strings.TrimSpace(body) != "" {
				fact.Citations[j].Quote = body
			}
		}
	}
}
