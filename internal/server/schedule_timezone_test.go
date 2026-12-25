package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSchedulerTimezoneUsesLoadedRules(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	const fiveHours = 5 * 60 * 60
	for _, tc := range []struct {
		label string
		zone  *time.Location
		want  string
	}{
		{"named", newYork, "America/New_York"},
		{"utc", time.UTC, "UTC"},
		{"unnamed", time.FixedZone("", 90*60), "UTC+01:30"},
		{"unknown name", time.FixedZone("Invalid/Zone", 8*60*60), "UTC+08:00"},
		{"same offset, different transition bounds", time.FixedZone("America/New_York", -fiveHours), "UTC-05:00"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if got := schedulerTimezone(instant.In(tc.zone), ""); got != tc.want {
				t.Fatalf("schedulerTimezone = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSchedulerTimezoneIdentifiesLocalZoneinfo(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "zoneinfo", "Etc", "UTC")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	localtime := filepath.Join(dir, "localtime")
	if err := os.Symlink(target, localtime); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	copied := filepath.Join(dir, "copied")
	if err := os.WriteFile(copied, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	instant := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		label, name, localtime, want string
		offset                       int
	}{
		{label: "system symlink", name: "Local", localtime: localtime, want: "Etc/UTC"},
		{label: "absolute TZ path", name: target, want: "Etc/UTC"},
		{label: "stale system symlink", name: "Local", localtime: localtime, offset: 3600, want: "UTC+01:00"},
		{label: "copied timezone file", name: "Local", localtime: copied, want: "UTC+00:00"},
		{label: "missing timezone file", name: "Local", localtime: filepath.Join(dir, "missing"), offset: -7 * 3600, want: "UTC-07:00"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			at := instant.In(time.FixedZone(tc.name, tc.offset))
			if got := schedulerTimezone(at, tc.localtime); got != tc.want {
				t.Fatalf("schedulerTimezone = %q, want %q", got, tc.want)
			}
		})
	}
}
