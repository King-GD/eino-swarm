package server

import (
	"path/filepath"
	"strings"
	"time"
)

// systemLocaltime is the Unix platform timezone file used by time.Local.
const systemLocaltime = "/etc/localtime"

// schedulerTimezone names the zone already loaded by the engine. On systems
// where Go only names it "Local", a zoneinfo path can identify its IANA name.
func schedulerTimezone(at time.Time, localtimePath string) string {
	name := at.Location().String()
	if name == "Local" {
		name = localtimePath
	}
	if filepath.IsAbs(name) {
		resolved, err := filepath.EvalSymlinks(name)
		if err != nil {
			return at.Format("UTC-07:00")
		}
		_, name, _ = strings.Cut(filepath.ToSlash(resolved), "/zoneinfo/")
	}
	if name != "" && name != "Local" {
		if loc, err := time.LoadLocation(name); err == nil {
			// A changed system link can point away from the rules Go loaded
			// earlier. Require the current offset and transition bounds to agree.
			candidate := at.In(loc)
			start, end := at.ZoneBounds()
			candidateStart, candidateEnd := candidate.ZoneBounds()
			_, offset := at.Zone()
			_, candidateOffset := candidate.Zone()
			if offset == candidateOffset && start.Equal(candidateStart) && end.Equal(candidateEnd) {
				return name
			}
		}
	}
	return at.Format("UTC-07:00")
}
