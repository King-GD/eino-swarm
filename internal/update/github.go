package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

const checkTTL = 6 * time.Hour

var updateTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	return transport
}()

// Offer is one newer build on the public release.
type Offer struct {
	Version      string `json:"version"`
	PageURL      string `json:"page_url"`
	AssetURL     string `json:"asset_url"`
	AssetName    string `json:"asset_name"`
	DownloadOnly bool   `json:"download_only,omitempty"`
	digest       string // Host-only GitHub asset digest, never supplied by a client.
}

func verifiedHostDigest(raw string) bool {
	digest, ok := strings.CutPrefix(raw, "sha256:")
	if !ok || len(digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// Result is what GET /api/update returns. Status is current, available,
// restarting, pending, unsupported, or error. Message is for the person reading the menu.
type Result struct {
	Status         string `json:"status"`
	RestartVersion string `json:"restart_version,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Current        string `json:"current,omitempty"`
	Message        string `json:"message,omitempty"`
	Offer          *Offer `json:"offer,omitempty"`
}

// Checker is the desktop update feed the HTTP server calls.
type Checker interface {
	Check(ctx context.Context, fresh bool) Result
	Apply(ctx context.Context, version string, desktopPIDs []int) error
}

// Service checks desktop releases and installs eligible paired host updates.
type Service struct {
	Current string
	// DataDir and Mock preserve the engine instance when reopening the app.
	DataDir string
	Mock    bool
	Arch    string
	OS      string
	Fetch   func(ctx context.Context, rawURL string) (*http.Response, error)
	Exe     func() (string, error)
	Open    func(app string) error
	Signal  func(pid int)
	Now     func() time.Time
	Spawn   func(script string) error

	verifyMac            func(context.Context, string, string, string) error
	verifyWindowsVersion func(context.Context, string, string) error

	mu       sync.Mutex
	cache    *cached
	applying bool
	progress Progress
	// Keep the descriptor reachable until this engine exits after a restart.
	install *lease.Hold
	windows *windowsHost
}

type cached struct {
	at     time.Time
	result Result
}

func (s *Service) arch() string {
	if s.Arch != "" {
		return s.Arch
	}
	return HostArch()
}

func (s *Service) os() string {
	if s.OS != "" {
		return s.OS
	}
	return hostOS()
}

func hostOS() string {
	return system(runtime.GOOS, runtime.GOARCH)
}

func system(goos, goarch string) string {
	if archFor(goos, goarch) == "" {
		return "other"
	}
	return goos
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Check reads the newest release for this desktop platform. A fresh check ignores the
// six-hour memory cache the automatic banner uses.
func (s *Service) Check(ctx context.Context, fresh bool) Result {
	// The phone and the window share an installer. Once the launch has
	// been accepted this process can only report the pending restart,
	// even if a check started before the phone confirmed the install.
	if s.installProgress().Stage == "restarting" {
		return Result{Status: "restarting", Current: Canonical(s.Current)}
	}
	result := s.checkRelease(ctx, fresh)
	if s.installProgress().Stage == "restarting" {
		return Result{Status: "restarting", Current: result.Current}
	}
	return result
}

func (s *Service) checkRelease(ctx context.Context, fresh bool) Result {
	current := Canonical(s.Current)
	if archFor(s.os(), s.arch()) == "" {
		return Result{Status: "unsupported", Current: s.Current}
	}
	if current == "" {
		return Result{Status: "unsupported", Reason: "development", Current: s.Current, Message: "development build"}
	}
	// A cached offer belongs to the installed copy, never a temporary one.
	if s.os() == "darwin" {
		_, err := s.macUpdateBundle()
		if errors.Is(err, ErrTemporaryMacApp) {
			return Result{Status: "unsupported", Reason: TemporaryMacApp, Current: current, Message: err.Error()}
		}
		if err != nil && !errors.Is(err, errNotInstalled) {
			return Result{Status: "error", Current: current, Message: "Could not locate the running Mac app."}
		}
	}
	if !fresh {
		if hit, ok := s.freshCache(current); ok {
			return hit
		}
	}
	body, err := s.getJSON(ctx, LatestURL())
	if err != nil {
		return Result{Status: "error", Current: current, Message: err.Error()}
	}
	result, missing := s.classify(current, body)
	if missing {
		result = s.checkDesktopReleases(ctx, current)
	}
	s.store(current, result)
	return result
}

func (s *Service) checkDesktopReleases(ctx context.Context, current string) Result {
	best := Result{Status: "current", Current: current}
	for page := 1; page <= 10; page++ {
		body, err := s.getJSON(ctx, fmt.Sprintf("%s?per_page=100&page=%d", releasesURL, page))
		if err != nil {
			return Result{Status: "error", Current: current, Message: err.Error()}
		}
		var releases []releaseDoc
		if err := json.Unmarshal(body, &releases); err != nil {
			return Result{Status: "error", Current: current, Message: "the version response could not be read"}
		}
		for _, row := range releases {
			version := Canonical(row.TagName)
			if row.Draft || row.Prerelease || version == "" || !Newer(version, current) {
				continue
			}
			offer := s.pickAsset(version, row)
			if offer != nil && (best.Offer == nil || Newer(version, best.Offer.Version)) {
				best = Result{Status: "available", Current: current, Offer: offer}
			}
		}
		if len(releases) < 100 {
			return best
		}
	}
	return Result{Status: "error", Current: current, Message: "the release list exceeded the update search limit"}
}

func (s *Service) freshCache(current string) (Result, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil || s.cache.result.Current != current {
		return Result{}, false
	}
	age := s.now().Sub(s.cache.at)
	if age < 0 || age >= checkTTL {
		return Result{}, false
	}
	return s.cache.result, true
}

func (s *Service) store(current string, result Result) {
	if result.Status == "error" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := result
	copied.Current = current
	s.cache = &cached{at: s.now(), result: copied}
}

func (s *Service) getJSON(ctx context.Context, rawURL string) ([]byte, error) {
	return getReleaseJSON(ctx, rawURL, s.Fetch)
}

func getReleaseJSON(ctx context.Context, rawURL string, fetch func(context.Context, string) (*http.Response, error)) ([]byte, error) {
	res, err := fetchRelease(ctx, rawURL, fetch)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		msg := githubMessage(raw)
		if msg == "" {
			msg = res.Status
		}
		return nil, errors.New(msg)
	}
	return raw, nil
}

func (s *Service) fetch(ctx context.Context, rawURL string) (*http.Response, error) {
	return fetchRelease(ctx, rawURL, s.Fetch)
}

func fetchRelease(ctx context.Context, rawURL string, fetch func(context.Context, string) (*http.Response, error)) (*http.Response, error) {
	if fetch != nil {
		return fetch(ctx, rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "zwai")
	return defaultHTTPClient(AllowedDownload(rawURL) != "").Do(req)
}

func defaultHTTPClient(download bool) *http.Client {
	timeout := 30 * time.Second
	if download {
		// A package can legitimately take longer than a metadata request. Keep
		// the download bounded without cutting off a healthy slow body at 30s.
		timeout = 30 * time.Minute
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: updateTransport,
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			port := req.URL.Port()
			if req.URL.Scheme != "https" || req.URL.User != nil || (port != "" && port != "443") || !AllowedHost(req.URL.Hostname()) {
				return errors.New("update download left GitHub")
			}
			return nil
		},
	}
}

func githubMessage(raw []byte) string {
	var row struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &row) != nil {
		return ""
	}
	return strings.TrimSpace(row.Message)
}

// A valid, newer release with no matching desktop asset calls for a paged
// lookup. Keep that decision independent of errors shown in the menu.
func (s *Service) classify(current string, body []byte) (result Result, missing bool) {
	var row releaseDoc
	if err := json.Unmarshal(body, &row); err != nil {
		return Result{Status: "error", Current: current, Message: "the version response could not be read"}, false
	}
	if row.Draft || row.Prerelease {
		return Result{Status: "current", Current: current}, false
	}
	tag := Canonical(row.TagName)
	if tag == "" {
		msg := strings.TrimSpace(row.Message)
		if msg == "" {
			msg = "the version response could not be read"
		}
		return Result{Status: "error", Current: current, Message: msg}, false
	}
	if !Newer(tag, current) {
		return Result{Status: "current", Current: current}, false
	}
	offer := s.pickAsset(tag, row)
	if offer == nil {
		return Result{}, true
	}
	return Result{Status: "available", Current: current, Offer: offer}, false
}

type releaseDoc struct {
	TagName    string         `json:"tag_name"`
	HTMLURL    string         `json:"html_url"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Message    string         `json:"message"`
	Assets     []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
}

func (s *Service) pickAsset(version string, row releaseDoc) *Offer {
	if s.os() == "windows" {
		return pickWindowsAsset(version, s.arch(), row)
	}
	return pickDesktopAsset(version, DarwinAssetName(version, s.arch()), row, false)
}

func pickWindowsAsset(version, arch string, row releaseDoc) *Offer {
	return pickDesktopAsset(version, WindowsAssetName(version, arch), row, true)
}

// Both the browser and the in-place installer require one unambiguous URL
// for this exact release, platform and CPU.
func pickDesktopAsset(version, name string, row releaseDoc, downloadOnly bool) *Offer {
	tag := "v" + version
	if row.TagName != tag {
		return nil
	}
	root := "https://github.com/" + ReleaseRepo + "/releases/"
	link := root + "download/" + tag + "/" + name
	var found *Offer
	for _, asset := range row.Assets {
		if asset.Name != name {
			continue
		}
		if asset.URL != link || found != nil {
			return nil
		}
		found = &Offer{Version: version, PageURL: root + "tag/" + tag, AssetName: name, AssetURL: link,
			DownloadOnly: downloadOnly, digest: asset.Digest}
	}
	return found
}

// AllowedDownload accepts only this repo's release files on github.com.
// The byte redirect is checked separately, so a public file on the asset
// host is not enough.
func AllowedDownload(raw string) string {
	u := https(raw)
	if u == nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	prefix := "/" + ReleaseRepo + "/releases/download/"
	if !strings.HasPrefix(u.Path, prefix) {
		return ""
	}
	return u.String()
}

// AllowedPage is this repo's release page.
func AllowedPage(raw string) string {
	u := https(raw)
	if u == nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	if !strings.HasPrefix(u.Path, "/"+ReleaseRepo+"/releases/") {
		return ""
	}
	return u.String()
}

// AllowedHost is github.com or a host GitHub redirects release bytes to.
func AllowedHost(host string) bool {
	switch strings.ToLower(host) {
	case "github.com", "api.github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
		"github-releases.githubusercontent.com":
		return true
	default:
		return false
	}
}

func https(raw string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil
	}
	return u
}
