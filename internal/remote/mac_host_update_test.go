//go:build unix

package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/update"
)

// The actual desktop checker, installer and sealed phone messages must agree
// on the canonical versions, even when the build string includes a tag prefix.
func TestPairedMacCheckAndRefusedArchiveAcrossReconnect(t *testing.T) {
	e := testEngine(t)
	r := newHostLinkRelay(t, e)
	p := r.phone(t)
	exe := filepath.Join(t.TempDir(), "zwai.app", "Contents", "MacOS", "zwai")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	name := update.DarwinAssetName("1.2.4", "arm64")
	url := "https://github.com/" + update.ReleaseRepo + "/releases/download/v1.2.4/" + name
	doc := fmt.Sprintf(`{"tag_name":"v1.2.4","assets":[{"name":%q,"browser_download_url":%q,"digest":"sha256:%064d"}]}`, name, url, 1)
	var checks, downloads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	mac := &update.Service{
		OS: "darwin", Arch: "arm64", DataDir: e.Config().DataDir(), Current: "v1.2.3",
		Exe: func() (string, error) { return exe, nil },
		Fetch: func(ctx context.Context, raw string) (*http.Response, error) {
			switch raw {
			case update.LatestURL():
				checks.Add(1)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(doc))}, nil
			case url:
				if downloads.Add(1) != 1 {
					return nil, errors.New("unexpected repeated download")
				}
				close(started)
				select {
				case <-release:
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("incorrect bytes"))}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return nil, errors.New("unexpected request")
		},
		Open:   func(string) error { t.Error("unexpected launch"); return errors.New("unexpected launch") },
		Signal: func(int) { t.Error("unexpected signal") },
	}
	options, ok := mac.MacHostOptions(func() bool { return true }, func() []int { return []int{42} })
	if !ok {
		t.Fatal("installed Mac refused pairing")
	}
	service := update.NewHostService(t.Context(), mac.DataDir, mac.Current, options,
		func() (func(), error) { return func() {}, nil }, slog.New(slog.DiscardHandler))
	t.Cleanup(service.Close)
	r.host.SetVersion(mac.Current)
	r.host.SetHostUpdater(service)
	meta := hostUpdateRPC(t, p, Request{ID: "meta", Op: OpMeta})
	if !meta.HostUpdateSupported || meta.HostVersion != "1.2.3" {
		t.Fatalf("phone received supported=%t, version=%q", meta.HostUpdateSupported, meta.HostVersion)
	}
	for i, fresh := range []bool{false, false, true} {
		res := hostUpdateRPC(t, p, Request{ID: fmt.Sprintf("check-%d", i), Op: OpHostUpdateCheck, Fresh: fresh})
		offer := res.HostUpdateOffer
		if !res.OK || offer == nil || offer.Current != meta.HostVersion || offer.Offer == nil || offer.Offer.Version != "1.2.4" {
			t.Fatalf("phone offer: %+v", offer)
		}
		wire, err := json.Marshal(res)
		if err != nil || strings.Contains(string(wire), url) || strings.Contains(string(wire), "sha256") {
			t.Fatalf("private release details in %s: %v", wire, err)
		}
	}
	if checks.Load() != 2 || downloads.Load() != 0 {
		t.Fatalf("unexpected unconfirmed work: checks=%d downloads=%d", checks.Load(), downloads.Load())
	}
	start := Request{ID: "start", Op: OpHostUpdateStart, Version: "1.2.4", OperationID: confirmedHostUpdate, HostUpdateVerify: true}
	if got := hostUpdateRPC(t, p, start); !got.OK || got.HostUpdate == nil || got.HostUpdate.Stage != "checking" {
		t.Fatalf("start: %+v", got)
	}
	awaitHostUpdateSignal(t, started)
	r.reconnect(t, p)
	status := Request{ID: "status", Op: OpHostUpdateStatus, OperationID: confirmedHostUpdate}
	got := hostUpdateRPC(t, p, status)
	if !got.OK || got.HostVersion != meta.HostVersion || got.HostUpdate == nil || got.HostUpdate.Stage != "downloading" || got.HostUpdateChallenge != "" {
		t.Fatalf("progress after reconnect: %+v", got)
	}
	close(release)
	for deadline := time.Now().Add(5 * time.Second); ; {
		got = hostUpdateRPC(t, p, status)
		if !got.OK || got.HostUpdate == nil || time.Now().After(deadline) {
			t.Fatalf("missing failure report: %+v", got)
		}
		if got.HostUpdate.Stage == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	wire, err := json.Marshal(got)
	if err != nil || got.HostUpdate.Error == "" || strings.Contains(string(wire), "Linux") || strings.Contains(string(wire), exe) {
		t.Fatalf("invalid failure report: %s %v", wire, err)
	}
	start.ID = "replay"
	replay := hostUpdateRPC(t, p, start)
	if !replay.OK || replay.HostUpdate == nil || *replay.HostUpdate != *got.HostUpdate || checks.Load() != 3 || downloads.Load() != 1 {
		t.Fatal("replay changed the outcome or installed again")
	}
	if raw, err := os.ReadFile(exe); err != nil || string(raw) != "original" {
		t.Fatalf("installed bytes changed after refusal: %v", err)
	}
}
