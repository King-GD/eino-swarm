package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const filePageCount = 540

type filePagesFixture struct{ results string }

func fixturePageFile(index int) string {
	return fmt.Sprintf("paginated-%04d-%s.txt", index, strings.Repeat("f", 54))
}

func prepareFilePages(taskDir string) (*filePagesFixture, error) {
	fixture := &filePagesFixture{results: filepath.Join(taskDir, "results")}
	nested := filepath.Join(fixture.results, "nested")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		return nil, err
	}
	for index := range filePageCount {
		if err := os.WriteFile(filepath.Join(fixture.results, fixturePageFile(index)), []byte("A saved workspace result."), 0o600); err != nil {
			return nil, err
		}
	}
	return fixture, os.WriteFile(filepath.Join(nested, "stale-inventory.txt"), []byte("Earlier nested result."), 0o600)
}

func (f *filePagesFixture) serve(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/fixture/file-pages/state":
		entries, err := os.ReadDir(f.results)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return true
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		data(w, names)
	case r.Method == http.MethodPost && r.URL.Path == "/fixture/file-pages/change":
		switch r.URL.Query().Get("phase") {
		case "list":
			index, err := strconv.Atoi(r.URL.Query().Get("remove"))
			if err != nil || index < 0 || index >= filePageCount {
				http.Error(w, "unknown fixture file", http.StatusBadRequest)
				return true
			}
			removed := fixturePageFile(index)
			addedEarly := "paginated-0000-early.txt"
			addedLate := "paginated-9999-late.txt"
			if err := f.change(removed, addedEarly); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			if err := os.WriteFile(filepath.Join(f.results, addedLate), []byte("A later workspace result."), 0o600); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			data(w, map[string]string{"removed": removed, "addedEarly": addedEarly, "addedLate": addedLate})
		case "search":
			if err := f.change("nested/stale-inventory.txt", "nested/current-inventory.txt"); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return true
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unknown phase", http.StatusBadRequest)
		}
	default:
		return false
	}
	return true
}

func (f *filePagesFixture) change(removed, added string) error {
	if err := os.Remove(filepath.Join(f.results, removed)); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.results, added), []byte("A new workspace result."), 0o600)
}
