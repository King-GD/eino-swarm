// Package release publishes one GitHub Release that carries the Mac
// desktop zip, the Android sideload APK, and, when that platform is
// selected, both Windows desktop zips. A missing file for the selected
// platform is a failed release, not a partial success. Platform retries
// can upload one platform's installer set.
package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/update"
)

// AndroidAPKName is the sideload package the phone installer looks for.
func AndroidAPKName(version string) string {
	return "zwai-" + update.Canonical(version) + "-android.apk"
}

// Options is one publish. Dir is where the zip and apk already sit.
type Options struct {
	Version  string
	Dir      string
	Platform string // empty requires both installers; android or macos permits independent delivery
	Target   string // verified source SHA, supplied by the unified release preflight
	// ExpectedSHA256 pins selected installer basenames to accepted or public bytes.
	ExpectedSHA256 map[string]string
	// Run executes a command. Nil uses exec.Command.
	Run func(name string, args ...string) (string, error)
	// LookPath finds gh. Nil uses exec.LookPath.
	LookPath func(file string) (string, error)
}

// Preflight rejects a version the two installers cannot share, and a
// machine with no gh. It does not build or upload.
func Preflight(opts Options) error {
	if update.Canonical(opts.Version) == "" {
		return fmt.Errorf("release version must be major.minor.patch, got %q", opts.Version)
	}
	look := opts.LookPath
	if look == nil {
		look = exec.LookPath
	}
	if _, err := look("gh"); err != nil {
		return errors.New("gh is not on PATH; log in with gh auth login")
	}
	return nil
}

// Assets is the apk plus every darwin zip for this version in dir.
// The apk and at least one zip are required.
func Assets(dir, version string) ([]string, error) {
	name := update.Canonical(version)
	if name == "" {
		return nil, fmt.Errorf("release version must be major.minor.patch, got %q", version)
	}
	apk := filepath.Join(dir, AndroidAPKName(name))
	if _, err := os.Stat(apk); err != nil {
		return nil, fmt.Errorf("android apk missing: %s", apk)
	}
	matches, err := filepath.Glob(filepath.Join(dir, "zwai-"+name+"-darwin-*.zip"))
	if err != nil {
		return nil, err
	}
	var zips []string
	for _, match := range matches {
		base := filepath.Base(match)
		if base != update.DarwinAssetName(name, "arm64") && base != update.DarwinAssetName(name, "amd64") {
			continue
		}
		zips = append(zips, match)
	}
	if len(zips) == 0 {
		return nil, fmt.Errorf("macOS zip missing: %s", filepath.Join(dir, "zwai-"+name+"-darwin-*.zip"))
	}
	return append([]string{apk}, zips...), nil
}

// Publish uploads the apk and the darwin zip(s) onto tag vX.Y.Z.
// A missing release is created. An existing one is updated in place.
// Other releases are left alone.
func Publish(opts Options) error {
	if err := Preflight(opts); err != nil {
		return err
	}
	files, err := Assets(opts.Dir, opts.Version)
	if opts.Platform != "" {
		files, err = platformAssets(opts.Dir, opts.Version, opts.Platform)
	}
	if err != nil {
		return err
	}
	if opts.ExpectedSHA256 != nil {
		if opts.Platform != "macos" && len(opts.ExpectedSHA256) != len(files) {
			return errors.New("expected SHA-256 must identify every installer for the selected platform")
		}
		dir, err := os.MkdirTemp("", "zwai-release-assets-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		files, err = stageAcceptedAssets(dir, files, opts.ExpectedSHA256)
		if err != nil {
			return err
		}
	}
	tag := "v" + update.Canonical(opts.Version)
	run := opts.Run
	if run == nil {
		run = runCommand
	}
	exists, err := releaseExists(run, tag)
	if err != nil {
		return err
	}
	if exists {
		pending, err := missingAssets(run, tag, files)
		if err != nil {
			return err
		}
		if len(pending) == 0 {
			return nil
		}
		args := append([]string{"release", "upload", tag}, pending...)
		if _, err := run("gh", args...); err != nil {
			return fmt.Errorf("upload %s: %w", tag, err)
		}
	} else {
		args := []string{"release", "create", tag, "--title", tag, "--notes", "zwai " + update.Canonical(opts.Version) + "; platform delivery is tracked separately"}
		if opts.Target != "" {
			args = append(args, "--target", opts.Target)
		}
		args = append(args, files...)
		if _, err := run("gh", args...); err != nil {
			return fmt.Errorf("create %s: %w", tag, err)
		}
	}
	return verify(run, tag, files)
}

// Stage only the pinned files. The caller may have kept other macOS architectures
// in bin, and the original path can change before gh opens it.
func stageAcceptedAssets(dir string, paths []string, expected map[string]string) ([]string, error) {
	var staged []string
	for _, path := range paths {
		name := filepath.Base(path)
		digest, selected := expected[name]
		if !selected {
			continue
		}
		target := filepath.Join(dir, name)
		if err := copyAcceptedAsset(path, target, digest); err != nil {
			return nil, err
		}
		staged = append(staged, target)
	}
	if len(staged) == 0 || len(staged) != len(expected) {
		return nil, errors.New("expected SHA-256 names must match the selected installers")
	}
	return staged, nil
}

func copyAcceptedAsset(path, target, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(output, digest), file)
	if err := errors.Join(copyErr, output.Close()); err != nil {
		return err
	}
	if actual := hex.EncodeToString(digest.Sum(nil)); actual != expected {
		return fmt.Errorf("%s differs from expected SHA-256 before upload", filepath.Base(path))
	}
	return nil
}

func releaseExists(run func(string, ...string) (string, error), tag string) (bool, error) {
	out, err := run("gh", "release", "view", tag, "--json", "tagName")
	if err == nil {
		return true, nil
	}
	text := out + "\n" + err.Error()
	if strings.Contains(strings.ToLower(text), "not found") {
		return false, nil
	}
	return false, fmt.Errorf("view %s: %w", tag, err)
}

func platformAssets(dir, version, platform string) ([]string, error) {
	if update.Canonical(version) == "" {
		return nil, fmt.Errorf("invalid version")
	}
	if platform == "android" {
		file := filepath.Join(dir, AndroidAPKName(version))
		if _, err := os.Stat(file); err != nil {
			return nil, err
		}
		return []string{file}, nil
	}
	if platform == "linux" {
		var files []string
		for _, arch := range []string{"amd64", "arm64"} {
			file := filepath.Join(dir, update.LinuxAssetName(version, arch))
			if _, err := os.Stat(file); err != nil {
				return nil, fmt.Errorf("linux archive missing: %s", file)
			}
			files = append(files, file)
		}
		return files, nil
	}
	if platform == "windows" {
		var files []string
		for _, arch := range []string{"amd64", "arm64"} {
			file := filepath.Join(dir, update.WindowsAssetName(version, arch))
			if _, err := os.Stat(file); err != nil {
				return nil, fmt.Errorf("windows zip missing: %s", file)
			}
			files = append(files, file)
		}
		return files, nil
	}
	if platform != "macos" {
		return nil, fmt.Errorf("unknown platform %q", platform)
	}
	var files []string
	for _, arch := range []string{"arm64", "amd64"} {
		file := filepath.Join(dir, update.DarwinAssetName(version, arch))
		if _, err := os.Stat(file); err == nil {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("macOS zip missing")
	}
	return files, nil
}

// Existing names are immutable: retries must prove content identity before upload.
func missingAssets(run func(string, ...string) (string, error), tag string, files []string) ([]string, error) {
	out, err := run("gh", "release", "view", tag, "--json", "assets,tagName")
	if err != nil {
		return nil, fmt.Errorf("verify %s: %w", tag, err)
	}
	var body struct {
		TagName string `json:"tagName"`
		Assets  []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(out), &body); err != nil {
		return nil, fmt.Errorf("verify %s: %w", tag, err)
	}
	if body.TagName != tag {
		return nil, fmt.Errorf("verify %s: tag is %q", tag, body.TagName)
	}
	have := map[string]string{}
	for _, asset := range body.Assets {
		have[asset.Name] = asset.Digest
	}
	var missing []string
	for _, file := range files {
		digest, exists := have[filepath.Base(file)]
		if !exists {
			missing = append(missing, file)
			continue
		}
		contents, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(contents)
		if digest != "sha256:"+hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("verify %s: digest mismatch or unavailable for %s; refusing overwrite", tag, filepath.Base(file))
		}
	}
	return missing, nil
}

func verify(run func(string, ...string) (string, error), tag string, files []string) error {
	missing, err := missingAssets(run, tag, files)
	if err != nil {
		return err
	}
	if len(missing) != 0 {
		return fmt.Errorf("verify %s: missing %s", tag, filepath.Base(missing[0]))
	}
	return nil
}

func runCommand(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}
