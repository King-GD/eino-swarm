// Command release uploads already-built installers for one verified version.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/LubyRuffy/eino-swarm/internal/release"
)

func main() {
	if err := publish(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func publish(args []string) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	version := flags.String("version", "", "release version, major.minor.patch")
	dir := flags.String("dir", "bin", "directory containing the zip and apk")
	check := flags.Bool("check", false, "validate the version and gh, then exit")
	platform := flags.String("platform", "", "installer platform: android, macos, windows, or linux; empty requires the apk and a mac zip")
	target := flags.String("target", "", "verified full main source SHA")
	var expected map[string]string
	flags.Func("expected-sha256", "JSON map of selected installer basenames to verified SHA-256 digests", func(value string) error {
		var digests map[string]string
		if err := json.Unmarshal([]byte(value), &digests); err != nil || len(digests) == 0 {
			return fmt.Errorf("expected-sha256 must be a non-empty JSON map of installer digests")
		}
		expected = digests
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return err
	}
	opts := release.Options{Version: *version, Dir: *dir, Platform: *platform, Target: *target, ExpectedSHA256: expected}
	if *check {
		return release.Preflight(opts)
	}
	return release.Publish(opts)
}
