package memory

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
)

// SkillQuality reports structural evidence in a single revision. A wording
// match is a navigation aid for a reviewer, never a task acceptance result.
type SkillQuality struct {
	Name string `json:"name"`
	// ContentRevision matches the task-read receipt. DocumentSHA256 includes
	// the original Markdown bytes, for checking a future apply operation.
	ContentRevision string             `json:"content_revision"`
	DocumentSHA256  string             `json:"document_sha256"`
	IndexListed     bool               `json:"index_listed"`
	IndexChars      int                `json:"index_chars"`
	BodyChars       int                `json:"body_chars"`
	Observations    []SkillObservation `json:"observations"`
	Overlap         []SkillOverlap     `json:"overlap"`
}

type SkillObservation struct {
	Kind     string `json:"kind"`
	Location string `json:"location"`
	Line     int    `json:"line,omitempty"` // One-based line within the trimmed body.
	Found    bool   `json:"found"`
}

type SkillOverlap struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

var skillQualityMarkers = []struct {
	kind    string
	pattern *regexp.Regexp
}{
	{"applicability", regexp.MustCompile(`(?i)\b(?:when|if|before|applies|use for|use on|for tasks)\b|适用|用于|前提|前置|当|遇到|触发|时[，。；：]`)},
	{"steps", regexp.MustCompile("(?i)^\\s*(?:[0-9]+[.)、]\\s*|[-*+]\\s+)|`[^`]+`|\\b(?:run|set|open|read|write|copy|check|use|select|remove|add)\\b|执行|先.{1,24}再|运行|改为|读取|写入|选择|限定|核对")},
	{"verification", regexp.MustCompile(`(?i)\b(?:verify|verification|validate|assert|expect|confirm|ensure|check)\b|验证|验收|核验|校验|断言|确认|应当|预期`)},
	{"recovery", regexp.MustCompile(`(?i)\b(?:on error|on failure|recover|recovery|fallback|rollback|fails|failed|retry)\b|失败|异常|报错|回退|回滚|恢复|重试|若见`)},
}

// AssessSkillQuality reads the same catalog ordering as the prompt. It does
// not record a task view. It exposes both the returned content's revision and
// the complete file's hash, including front matter and original whitespace.
func (s *Store) AssessSkillQuality(name string, indexMax int) (SkillQuality, error) {
	if err := ValidSkillName(name); err != nil {
		return SkillQuality{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	document, err := s.readSkillRevisionDocument(s.skillPath(name))
	if err != nil {
		return SkillQuality{}, err
	}
	catalog, err := s.loadAllSkills()
	if err != nil {
		return SkillQuality{}, err
	}
	skill := s.skillFromDocument(name, document)
	result := SkillQuality{
		Name: name, ContentRevision: skill.ContentDigest,
		DocumentSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(document))),
		IndexChars:     skill.IndexChars, BodyChars: skill.BodyChars,
		Observations: skillObservations(skill), Overlap: []SkillOverlap{},
	}
	for i, other := range catalog {
		if other.Name == name {
			result.IndexListed = indexMax <= 0 || i < indexMax
			continue
		}
		if reason := skillOverlap(name, skill.Description, skill.Body, other); reason != "" {
			result.Overlap = append(result.Overlap, SkillOverlap{Name: other.Name, Reason: reason})
		}
	}
	return result, nil
}

func skillObservations(skill Skill) []SkillObservation {
	observations := make([]SkillObservation, len(skillQualityMarkers))
	for i, marker := range skillQualityMarkers {
		observations[i] = SkillObservation{Kind: marker.kind, Location: "body"}
		if i == 0 && marker.pattern.MatchString(skill.Description) {
			observations[i] = SkillObservation{Kind: marker.kind, Location: "description", Found: true}
		}
	}
	var fence string
	for i, line := range strings.Split(skill.Body, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			content := strings.TrimLeft(trimmed, trimmed[:1])
			fence = trimmed[:len(trimmed)-len(content)]
			continue
		}
		for j, marker := range skillQualityMarkers {
			if !observations[j].Found && marker.pattern.MatchString(line) {
				observations[j].Found = true
				observations[j].Line = i + 1
			}
		}
	}
	return observations
}
