package engine

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func validateStandaloneSubjectShape(subject graph.SubjectInput) error {
	if subject.ID != "" || subject.Version != 0 || subject.Ref != "" || (subject.Status != "" && subject.Status != graph.StatusLead) {
		return fmt.Errorf("%w: a new standalone subject must be a lead without an id, ref or version", graph.ErrInvalid)
	}
	return nil
}

func (s graphSemanticSource) canonicalSemanticSubject(subject graph.SubjectInput) graph.SubjectInput {
	subject.Attrs, _ = graph.MustDefault().PublicAttrs(subject.Kind, subject.Attrs)
	semanticEvidenceLabel(subject.Kind, subject.Attrs, subject.Citations)
	s.resolveFileCitation(subject.Kind, subject.Attrs, subject.Citations)
	subjects := []graph.SubjectInput{subject}
	normalizeGraphAddressLiterals(subjects)
	return subjects[0]
}

func (s graphSemanticSource) reviewNewStandaloneSubject(owner string, subject graph.SubjectInput) error {
	if err := validateStandaloneSubjectShape(subject); err != nil {
		return err
	}
	subject.Citations = s.expandPassageCitations(subject.Citations)
	subject = graph.ClassifyRepositorySubject(s.canonicalSemanticSubject(subject))
	kind := graph.MustDefault().Kind(subject.Kind)
	if kind == nil {
		return fmt.Errorf("%w: unknown subject kind %q", graph.ErrInvalid, subject.Kind)
	}
	attrs, err := kind.Clean(subject.Attrs)
	if err != nil {
		return err
	}
	if _, err := kind.IdentityKeys(attrs); err != nil {
		return err
	}
	_, err = s.graphReviewExcerpts(owner, subject.Citations)
	return err
}

// Repair may remove a bad attribute or reduce a phrase to its entity name.
// It cannot select a different entity, use evidence from another slot, or
// submit other changes from the repair request.
func (s graphSemanticSource) mergeStandaloneSubjectRepair(proposal, reply graphSemanticProposal, index int) (graphSemanticProposal, bool) {
	if len(reply.Subjects) != 1 || len(reply.Facts)+len(reply.LinkEdits)+len(reply.Todos) != 0 {
		return proposal, false
	}
	before, after := proposal.Subjects[index], reply.Subjects[0]
	if validateStandaloneSubjectShape(after) != nil {
		return proposal, false
	}
	before.Citations = s.expandPassageCitations(before.Citations)
	after.Citations = s.expandPassageCitations(after.Citations)
	previous := graph.ClassifyRepositorySubject(s.canonicalSemanticSubject(before))
	repaired := graph.ClassifyRepositorySubject(s.canonicalSemanticSubject(after))
	name := standaloneRepairName(repaired)
	if name == "" || len(after.Citations) == 0 || !sameStandaloneRepairIdentity(previous, repaired, name) {
		return proposal, false
	}
	nameCited := false
	for _, cite := range after.Citations {
		if cite.Quote == "" || !slices.ContainsFunc(before.Citations, func(original graph.Citation) bool {
			if original.SourceRef != cite.SourceRef || (original.Passage != "" && original.Passage != cite.Passage) {
				return false
			}
			if original.Quote != "" {
				return strings.Contains(original.Quote, cite.Quote)
			}
			// A valid passage locator would already have expanded to a quote.
			// When only a ref was selected, repair may fill in exact text from
			// that same current offered source. Preflight checks its occurrence.
			return original.SourceRef != 0 && original.Passage == "" && s.checkItemCitations([]graph.Citation{cite}) == nil
		}) {
			return proposal, false
		}
		nameCited = nameCited || strings.Contains(" "+standaloneIdentityWords(cite.Quote)+" ", " "+name+" ")
	}
	if !nameCited {
		return proposal, false
	}
	proposal.Subjects = slices.Clone(proposal.Subjects)
	proposal.Subjects[index] = after
	return proposal, true
}

// When the original kind already identifies one entity, keep those catalog
// keys even if an unrelated attribute is invalid. Only an unusable identity
// may be reduced to a narrower name from the original proposed phrase.
func sameStandaloneRepairIdentity(before, after graph.SubjectInput, name string) bool {
	if kind := graph.MustDefault().Kind(before.Kind); kind != nil {
		known := make(map[string]any, len(before.Attrs))
		for key, value := range before.Attrs {
			if kind.Attr(key) != nil {
				known[key] = value
			}
		}
		if attrs, err := kind.Clean(known); err == nil {
			if keys, err := kind.IdentityKeys(attrs); err == nil {
				if before.Kind != after.Kind {
					return false
				}
				attrs, err := kind.Clean(after.Attrs)
				if err != nil {
					return false
				}
				next, err := kind.IdentityKeys(attrs)
				if err != nil || len(keys) != len(next) {
					return false
				}
				return !slices.ContainsFunc(keys, func(key graph.KeyValue) bool { return !slices.Contains(next, key) })
			}
		}
	}
	return strings.Contains(" "+standaloneRepairName(before)+" ", " "+name+" ")
}

func standaloneRepairName(subject graph.SubjectInput) string {
	if kind := graph.MustDefault().Kind(subject.Kind); kind != nil {
		return standaloneIdentityWords(kind.DisplayName(subject.Attrs))
	}
	name, _ := subject.Attrs["name"].(string)
	return standaloneIdentityWords(name)
}

func standaloneIdentityWords(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}
