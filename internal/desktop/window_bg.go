package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	windowBackgroundFileName = "window-bg.json"
	windowBackgroundMsgLimit = 256
)

var (
	defaultLightWindowBG = [3]byte{255, 255, 255}
	defaultDarkWindowBG  = [3]byte{14, 14, 17}
)

type windowBackgroundRecord struct {
	RGB [3]int `json:"rgb"`
}

// launchBackground picks the initial native window fill for dataDir.
// A valid saved colour from this data directory wins; otherwise it falls
// back to the OS appearance default so cold launch does not flash.
func launchBackground(dataDir string) application.RGBA {
	if rgb, ok := loadWindowBackground(dataDir); ok {
		return application.NewRGB(rgb[0], rgb[1], rgb[2])
	}
	rgb := defaultWindowBackground()
	return application.NewRGB(rgb[0], rgb[1], rgb[2])
}

func defaultWindowBackground() [3]byte {
	if systemPrefersDark() {
		return defaultDarkWindowBG
	}
	return defaultLightWindowBG
}

func loadWindowBackground(dataDir string) ([3]byte, bool) {
	if dataDir == "" {
		return [3]byte{}, false
	}
	path := filepath.Join(dataDir, windowBackgroundFileName)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return [3]byte{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return [3]byte{}, false
	}
	var record struct {
		RGB []*int `json:"rgb"`
	}
	if json.Unmarshal(raw, &record) != nil || len(record.RGB) != 3 {
		return [3]byte{}, false
	}
	var rgb [3]byte
	for i, ch := range record.RGB {
		if ch == nil || *ch < 0 || *ch > 255 {
			return [3]byte{}, false
		}
		rgb[i] = byte(*ch)
	}
	return rgb, true
}

func saveWindowBackground(dataDir string, rgb [3]byte) error {
	if dataDir == "" {
		return nil
	}
	if existing, ok := loadWindowBackground(dataDir); ok && existing == rgb {
		return nil
	}
	path := filepath.Join(dataDir, windowBackgroundFileName)
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("desktop: window background file must not be a symlink")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(windowBackgroundRecord{
		RGB: [3]int{int(rgb[0]), int(rgb[1]), int(rgb[2])},
	})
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

func windowBackgroundMessageHandler(expected, dataDir string, message string, origin *application.OriginInfo, save func(string, [3]byte) error) {
	if dataDir == "" || len(message) > windowBackgroundMsgLimit || origin == nil || !origin.IsMainFrame ||
		!sameDirectoryOrigin(expected, origin.Origin) || (origin.TopOrigin != "" && !sameDirectoryOrigin(expected, origin.TopOrigin)) {
		return
	}
	var receipt struct {
		Type   string `json:"type"`
		Colour []*int `json:"colour"`
	}
	if json.Unmarshal([]byte(message), &receipt) != nil || receipt.Type != "zwai:window-bg" || len(receipt.Colour) != 3 {
		return
	}
	var colour [3]byte
	for i, ch := range receipt.Colour {
		if ch == nil || *ch < 0 || *ch > 255 {
			return
		}
		colour[i] = byte(*ch)
	}
	_ = save(dataDir, colour)
}
