package memory

import (
	"encoding/hex"
	"encoding/json"
	"strings"
)

// TaskSkillRead identifies the catalog and content returned by a successful
// task tool. Turn and invocation identity belong to the host event.
type TaskSkillRead struct {
	Catalog  string `json:"catalog"`
	Name     string `json:"name"`
	Revision string `json:"revision"`
}

type taskSkillViewResult struct {
	// Keep the small receipt first. The durable tool result can clip the body
	// independently of what the model actually receives.
	TaskRead    TaskSkillRead `json:"task_read"`
	Success     bool          `json:"success"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Body        string        `json:"body"`
}

// TaskReadFromResult reads the bounded prefix of an actual skill_view result.
// A missing prefix (including pre-upgrade results) means unobserved.
func TaskReadFromResult(result string) *TaskSkillRead {
	const prefix = `{"task_read":`
	raw, ok := strings.CutPrefix(result, prefix)
	if !ok {
		return nil
	}
	// The receipt is generated from a catalog ID, a bounded skill name and
	// a SHA-256 digest. No reason to scan a long or malformed result.
	if len(raw) > 512 {
		raw = raw[:512]
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	var read TaskSkillRead
	if err := decoder.Decode(&read); err != nil {
		return nil
	}
	if !strings.HasPrefix(raw[decoder.InputOffset():], `,"success":true,`) ||
		strings.TrimSpace(read.Catalog) != read.Catalog || read.Catalog == "" ||
		ValidSkillName(read.Name) != nil {
		return nil
	}
	digest, err := hex.DecodeString(read.Revision)
	if err != nil || len(digest) != 32 {
		return nil
	}
	return &read
}
