package store

import (
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// An old writer used the physical-address kind for IP literals. When this
// owner already has that canonical IP, reuse its identity in read snapshots
// and project merges. Original observations, including the address's note,
// remain available in storage and the source receipts.
func (c *graphCuration) findIPAliases(tx *gorm.DB, owner string) error {
	var addresses []GraphSubject
	if err := tx.Select("id", "attrs").Where("owner_id = ? AND kind = 'address'", owner).Find(&addresses).Error; err != nil {
		return err
	}
	for _, address := range addresses {
		value, _ := address.Attrs["address"].(string)
		ip, err := graph.NormalizeIP(value)
		if err != nil {
			continue
		}
		var canonical string
		if err := tx.Model(&GraphSubjectKey{}).Select("subject_id").Where(`owner_id = ? AND kind = 'ip' AND key_name = 'ip' AND value = ?
			AND EXISTS (SELECT 1 FROM graph_subjects s WHERE s.id = graph_subject_keys.subject_id AND s.owner_id = graph_subject_keys.owner_id AND s.kind = 'ip')`,
			owner, ip).Scan(&canonical).Error; err != nil {
			return err
		}
		if canonical != "" {
			if c.aliases == nil {
				c.aliases = map[string]string{}
			}
			c.aliases[address.ID] = canonical
			delete(c.excluded, canonical)
			c.excluded[address.ID] = true
		}
	}
	return nil
}

func (c graphCuration) canonicalID(id string) string {
	if canonical := c.aliases[id]; canonical != "" {
		return canonical
	}
	return id
}

func (c graphCuration) withAliases(ids []string) []string {
	for old, canonical := range c.aliases {
		if slices.Contains(ids, canonical) {
			ids = append(ids, old)
		}
	}
	return ids
}

// graphLinks first resolves exact identity aliases, then removes edges that
// cannot be displayed or read. Rewired duplicate edges conserve evidence.
func (c graphCuration) graphLinks(links []GraphLink) []GraphLink {
	type identity struct{ from, to, rel string }
	known := make(map[identity]int, len(links))
	result := links[:0]
	for _, link := range links {
		link.FromID, link.ToID = c.canonicalID(link.FromID), c.canonicalID(link.ToID)
		if link.FromID == link.ToID || c.excluded[link.FromID] || c.excluded[link.ToID] {
			continue
		}
		key := identity{link.FromID, link.ToID, link.Rel}
		if i, seen := known[key]; seen {
			current := &result[i]
			if current.UnverifiedLegacyReplay != link.UnverifiedLegacyReplay {
				// Preserve an independent active assertion without absorbing
				// unsupported attributes from the historical edge.
				if current.Status == graph.LinkSuperseded || (link.Status != graph.LinkSuperseded && current.UnverifiedLegacyReplay) {
					*current = link
				}
				current.CorrectionUnavailable = true
				continue
			}
			current.CorrectionUnavailable = true
			current.Evidence = unionEvidence(current.Evidence, link.Evidence)
			for attr, value := range link.Attrs {
				if current.Attrs == nil {
					current.Attrs = map[string]any{}
				}
				if _, ok := current.Attrs[attr]; !ok {
					current.Attrs[attr] = value
				}
			}
			if current.FoundByTodo == "" {
				current.FoundByTodo = link.FoundByTodo
			}
			continue
		}
		known[key] = len(result)
		result = append(result, link)
	}
	return result
}
