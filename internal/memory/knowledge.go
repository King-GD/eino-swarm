package memory

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const (
	KnowledgeFile     = "KNOWLEDGE.md"
	MaxKnowledgeBytes = 1 << 20
)

var ErrKnowledgeFormat = errors.New("project knowledge must be UTF-8 text of at most 1 MiB")

type Knowledge struct {
	Text string `json:"text"`
	Rev  string `json:"rev"`
}

func (store *Store) Knowledge() (Knowledge, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.readKnowledge()
}

func (store *Store) readKnowledge() (Knowledge, error) {
	file, err := os.OpenInRoot(store.dir, KnowledgeFile)
	if errors.Is(err, os.ErrNotExist) {
		return Knowledge{Rev: noteFingerprint("")}, nil
	}
	if err != nil {
		return Knowledge{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaxKnowledgeBytes+1))
	if err != nil {
		return Knowledge{}, err
	}
	if len(body) > MaxKnowledgeBytes || !utf8.Valid(body) {
		return Knowledge{}, ErrKnowledgeFormat
	}
	return Knowledge{Text: string(body), Rev: noteFingerprint(string(body))}, nil
}

func (store *Store) SaveKnowledge(rev, text string) (Knowledge, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(text) > MaxKnowledgeBytes || !utf8.ValidString(text) {
		return Knowledge{}, ErrKnowledgeFormat
	}
	current, err := store.readKnowledge()
	if err != nil {
		return Knowledge{}, err
	}
	if current.Rev != rev {
		return current, ErrConflict
	}
	if current.Text == text {
		return current, nil
	}
	if err := os.MkdirAll(store.dir, dirPerm); err != nil {
		return Knowledge{}, err
	}
	temp, err := os.CreateTemp(store.dir, ".knowledge-*")
	if err != nil {
		return Knowledge{}, err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(text)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return Knowledge{}, err
	}
	if err := os.Rename(temp.Name(), filepath.Join(store.dir, KnowledgeFile)); err != nil {
		return Knowledge{}, err
	}
	return Knowledge{Text: text, Rev: noteFingerprint(text)}, nil
}
