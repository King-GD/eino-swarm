package store

import (
	"fmt"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func (w *graphWriter) legacyDirectoryCuration() (*graphCuration, error) {
	if w.directoryCuration == nil {
		curation, err := curateGraph(w.tx, w.owner())
		if err != nil {
			return nil, err
		}
		w.directoryCuration = &curation
	}
	return w.directoryCuration, nil
}

// The original replay receipt identifies directories that only ever had
// generated evidence. A fresh subject item is needed before any ref can use
// such a directory, including refs from otherwise unrelated links and to-dos.
func (w *graphWriter) requireDirectorySubjectObservation(subject *GraphSubject, citations []graph.Citation) error {
	if !w.strictEvidence || subject.Kind != "file" || subject.Status != graph.StatusLead ||
		subject.Version != 1 || subject.FoundByTodo != "" || w.observedDirectories[subject.ID] {
		return nil
	}
	if w.directoryCuration == nil {
		var local bool
		if err := w.tx.Raw(`SELECT EXISTS (SELECT 1 FROM turns
			WHERE id = ? AND thread_id = ? AND graph_replay AND graph_replay_mode = 'local')`,
			subject.TurnID, subject.ThreadID).Scan(&local).Error; err != nil || !local {
			return err
		}
	}
	curation, err := w.legacyDirectoryCuration()
	if err != nil || !curation.generatedDirectories[subject.ID] {
		return err
	}
	directory, _ := subject.Attrs["path"].(string)
	if directory == "" || !w.citesExactDirectory(directory, citations) {
		return errGraphUnobservedDirectory
	}
	if w.observedDirectories == nil {
		w.observedDirectories = make(map[string]bool)
	}
	w.observedDirectories[subject.ID] = true
	return nil
}

// A tombstone carries no new evidence for the claim it retires. Preserve
// its first version's provenance until a later current version has actually
// attested to the relationship.
func unprovenDirectoryLinkEvidence(link GraphLink) ([]graph.Evidence, bool) {
	if link.Rel != "in_directory" || link.FoundByTodo != "" {
		return nil, false
	}
	if link.Status == graph.LinkCurrent && link.Version == 1 && len(link.Attrs)+len(link.History) == 0 {
		return link.Evidence, true
	}
	if link.Status == graph.LinkSuperseded && len(link.History) > 0 {
		first := link.History[0]
		if first.Version == 1 && first.Status == graph.LinkCurrent && len(first.Attrs) == 0 &&
			!slices.ContainsFunc(link.History[1:], func(row GraphLinkVersion) bool { return row.Status != graph.LinkSuperseded }) {
			return first.Evidence, true
		}
	}
	return nil, false
}

// Old generated containment is separate from the directory subject. A
// verified listing must name this exact immediate member to reaffirm the
// relationship. An observation of the directory alone does not name a member.
func (w *graphWriter) requireDirectoryLinkObservation(link GraphLink, citations []graph.Citation) error {
	if !w.strictEvidence {
		return nil
	}
	if _, possible := unprovenDirectoryLinkEvidence(link); !possible {
		return nil
	}
	curation, err := w.legacyDirectoryCuration()
	if err != nil || !curation.generatedDirectoryLinks[link.ID] {
		return err
	}
	var subjects []GraphSubject
	if err := w.tx.Select("id", "attrs").Where("owner_id = ? AND kind = ? AND id IN ?", w.owner(), "file",
		[]string{link.FromID, link.ToID}).Find(&subjects).Error; err != nil {
		return err
	}
	var directory, child string
	for _, subject := range subjects {
		name, _ := subject.Attrs["path"].(string)
		if subject.ID == link.ToID {
			directory = name
		} else {
			child = name
		}
	}
	prefix := strings.TrimSuffix(directory, "/") + "/"
	if member, ok := strings.CutPrefix(child, prefix); directory != "" && ok && member != "" && !strings.Contains(member, "/") {
		for _, citation := range citations {
			source := w.citationCache[citation.SourceRef]
			if source.settlement && graphQuotedDirectoryReceipt(source, citation, directory, member) {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: a file locator alone does not establish a directory relationship; cite a directory listing that names this entry", graph.ErrInvalid)
}
