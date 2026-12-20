//go:build unix

package update

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacUpdateRefusesTemporaryCopiesBeforeCacheAndLock(t *testing.T) {
	for _, dir := range []string{"AppTranslocation/session/d", "zwai/desktop-recovery-session", "zwai/bundles/build"} {
		t.Run(dir, func(t *testing.T) {
			s, bin := recoveryService(t)
			s.DataDir = t.TempDir()
			if got := s.Check(t.Context(), false); got.Status != "available" {
				t.Fatalf("installed copy: %+v", got)
			}
			app, _ := InstalledApp(bin)
			target := filepath.Join(filepath.Dir(app), dir, "zwai.app")
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(app, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, app); err != nil {
				t.Fatal(err)
			}
			s.Fetch = func(context.Context, string) (*http.Response, error) {
				t.Error("temporary copy contacted the feed or downloaded an asset")
				return nil, os.ErrPermission
			}
			for _, path := range []string{target, app} {
				s.Exe = func() (string, error) { return macBinary(path), nil }
				if _, ok := s.DesktopHostOptions(authorizedMac, noMacWindows); ok {
					t.Fatal("phone offered an update")
				}
				for _, fresh := range []bool{false, true} {
					got := s.Check(t.Context(), fresh)
					if got.Status != "unsupported" || got.Reason != "temporary_mac_app" || got.Offer != nil || got.Current != s.Current || !strings.Contains(got.Message, "Applications") {
						t.Errorf("fresh=%t: %+v", fresh, got)
					}
				}
				if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, ErrTemporaryMacApp) {
					t.Errorf("stale install: %v", err)
				}
			}
			assertInstalledBytes(t, bin, "old")
			if _, err := os.Lstat(target + ".update-lock"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected lock: %v", err)
			}
		})
	}
}

func TestMacUpdateRechecksLocationAtLockAfterFeed(t *testing.T) {
	s, bin := recoveryService(t)
	app, _ := InstalledApp(bin)
	target := filepath.Join(filepath.Dir(app), "AppTranslocation", "session", "d", "zwai.app")
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	s.Fetch = func(_ context.Context, url string) (*http.Response, error) {
		if url != LatestURL() {
			t.Error("download after location changed")
			return nil, os.ErrPermission
		}
		if err := os.Rename(app, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, app); err != nil {
			t.Fatal(err)
		}
		return jsonResponse(releaseJSON("1.2.4", false, false)), nil
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, ErrTemporaryMacApp) {
		t.Errorf("install: %v", err)
	}
	if _, err := os.Lstat(target + ".update-lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created lock beside temporary app: %v", err)
	}
	assertInstalledBytes(t, bin, "old")
}
