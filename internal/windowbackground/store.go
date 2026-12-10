// Package windowbackground owns the solid desktop window color cached in one data directory.
package windowbackground

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const FileName = "window-bg.json"

// RGB is an opaque color with three byte-valued channels.
type RGB [3]byte

func (rgb *RGB) UnmarshalJSON(raw []byte) error {
	var channels []*byte
	if err := json.Unmarshal(raw, &channels); err != nil {
		return err
	}
	if len(channels) != len(rgb) {
		return errors.New("window background requires three color channels")
	}
	var next RGB
	for i, channel := range channels {
		if channel == nil {
			return errors.New("window background color channel is null")
		}
		next[i] = *channel
	}
	*rgb = next
	return nil
}

func Load(dataDir string) (RGB, bool) {
	if dataDir == "" {
		return RGB{}, false
	}
	path := filepath.Join(dataDir, FileName)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return RGB{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return RGB{}, false
	}
	var record struct {
		RGB *RGB `json:"rgb"`
	}
	if json.Unmarshal(raw, &record) != nil || record.RGB == nil {
		return RGB{}, false
	}
	return *record.RGB, true
}

func Save(dataDir string, rgb RGB) error {
	if dataDir == "" {
		return nil
	}
	if existing, ok := Load(dataDir); ok && existing == rgb {
		return nil
	}
	path := filepath.Join(dataDir, FileName)
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("window background file must not be a symlink")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(struct {
		RGB RGB `json:"rgb"`
	}{RGB: rgb})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".window-bg-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
