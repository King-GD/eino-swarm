//go:build unix

package update

import "github.com/LubyRuffy/eino-swarm/internal/lease"

// Use the native file identity in cross-platform installation tests.
func windowsBuildAt(path, version string) lease.Build { return lease.BuildAt(path, version) }
