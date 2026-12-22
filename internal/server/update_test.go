package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/gin-gonic/gin"
)

type updateStub struct {
	result update.Result
	err    error
	pids   []int
}

func TestPresenceRejectsPIDValuesThatCouldBecomeProcessGroups(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{presence: newPresence()}
	r := gin.New()
	r.POST("/api/presence", s.postPresence)
	for _, pid := range []string{"-1", "2147483648", "4294967295"} {
		req := httptest.NewRequest(http.MethodPost, "/api/presence", strings.NewReader(`{"surface":"desktop","pid":`+pid+`}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("unsafe native PID %s was registered: %d %s", pid, rec.Code, rec.Body.String())
		}
	}
}

func (s *updateStub) Check(context.Context, bool) update.Result { return s.result }

func (s *updateStub) Apply(_ context.Context, _ string, pids []int) error {
	s.pids = append([]int(nil), pids...)
	return s.err
}

func TestUpdateCheckAndInstall(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &updateStub{result: update.Result{
		Status: "available",
		Offer:  &update.Offer{Version: "1.2.4"},
	}}
	s := &Server{presence: newPresence(), updater: stub}
	r := gin.New()
	r.GET("/api/update", s.getUpdate)
	r.POST("/api/update", s.postUpdate)
	r.POST("/api/presence", s.postPresence)
	// Use the same body the native window sends; a manually seeded slot hid
	// a missing PID in the real launcher-to-presence chain.
	req := httptest.NewRequest(http.MethodPost, "/api/presence", strings.NewReader(`{"surface":"desktop","pid":4242}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var reserved struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reserved); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("presence %d %s: %v", rec.Code, rec.Body.String(), err)
	}
	if _, release, ok := s.presence.attach(reserved.ID); !ok {
		t.Fatal("attach")
	} else {
		defer release()
	}

	req = httptest.NewRequest(http.MethodGet, "/api/update?fresh=1", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available"`) {
		t.Fatalf("check %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "restarting") {
		t.Fatalf("apply %d %s", rec.Code, rec.Body.String())
	}
	if len(stub.pids) != 1 || stub.pids[0] != 4242 {
		t.Fatalf("pids %v", stub.pids)
	}
	stub.err = http.ErrServerClosed
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("failed apply %d", rec.Code)
	}
	stub.err = fmt.Errorf("install: %w", update.ErrBusy)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"update_busy"`) {
		t.Fatalf("concurrent install %d %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateAPITemporaryMacApp(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "AppTranslocation", "session", "d", "zwai.app", "Contents", "MacOS", "zwai")
	feed := &update.Service{
		Current: "1.2.3", OS: "darwin", Arch: "arm64",
		Exe: func() (string, error) { return exe, nil },
		Fetch: func(context.Context, string) (*http.Response, error) {
			t.Fatal("unexpected network request")
			return nil, nil
		},
	}
	s := &Server{presence: newPresence(), updater: feed}
	r := gin.New()
	r.GET("/api/update", s.getUpdate)
	r.POST("/api/update", s.postUpdate)
	for _, path := range []string{"/api/update", "/api/update?fresh=1"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var result update.Result
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK ||
			result.Status != "unsupported" || result.Reason != "temporary_mac_app" || result.Offer != nil {
			t.Fatalf("check %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"temporary_mac_app"`) ||
		!strings.Contains(rec.Body.String(), "Applications") || strings.Contains(rec.Body.String(), "AppTranslocation") {
		t.Fatalf("stale install: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWindowsUpdateAPIOffersADownloadButNoInPlaceInstall(t *testing.T) {
	gin.SetMode(gin.TestMode)
	name := update.WindowsAssetName("1.2.4", "arm64")
	url := "https://github.com/" + update.ReleaseRepo + "/releases/download/v1.2.4/" + name
	feed := &update.Service{Current: "1.2.3", OS: "windows", Arch: "arm64", Fetch: func(_ context.Context, u string) (*http.Response, error) {
		if u != update.LatestURL() {
			t.Fatalf("unexpected fetch %s", u)
		}
		body := fmt.Sprintf(`{"tag_name":"v1.2.4","assets":[{"name":%q,"browser_download_url":%q}]}`, name, url)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}}
	s := &Server{presence: newPresence(), updater: feed}
	r := gin.New()
	r.GET("/api/update", s.getUpdate)
	r.POST("/api/update", s.postUpdate)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/update?fresh=1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), url) || !strings.Contains(rec.Body.String(), `"download_only":true`) {
		t.Fatal(rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Windows") || feed.Progress().Stage != "idle" {
		t.Fatal(rec.Body.String())
	}
}

func TestUpdateWithoutAFeed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{presence: newPresence()}
	r := gin.New()
	r.GET("/api/update", s.getUpdate)
	r.POST("/api/update", s.postUpdate)
	req := httptest.NewRequest(http.MethodGet, "/api/update", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "unsupported") || strings.Contains(rec.Body.String(), "macOS") {
		t.Fatal(rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{"version":"1.2.4"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented || strings.Contains(rec.Body.String(), "macOS") {
		t.Fatalf("status %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(`{`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	s.updater = &updateStub{}
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body %d %s", rec.Code, rec.Body.String())
	}
}

type updateProgressStub struct {
	updateStub
	progress update.Progress
	apply    func(context.Context, string, []int) error
}

func (s *updateProgressStub) Progress() update.Progress { return s.progress }
func (s *updateProgressStub) Apply(ctx context.Context, version string, pids []int) error {
	if s.apply != nil {
		return s.apply(ctx, version, pids)
	}
	return s.updateStub.Apply(ctx, version, pids)
}

func TestUpdateProgressIsReadableWhileTheInstallRequestRuns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	started, release := make(chan struct{}), make(chan struct{})
	stub := &updateProgressStub{progress: update.Progress{Stage: "downloading", Version: "1.2.4", DownloadedBytes: 7, TotalBytes: 20}, apply: func(context.Context, string, []int) error { close(started); <-release; return nil }}
	s := &Server{presence: newPresence(), updater: stub}
	r := gin.New()
	r.GET("/api/update/progress", s.getUpdateProgress)
	r.POST("/api/update", s.postUpdate)
	ts := httptest.NewServer(r)
	defer ts.Close()
	type applyReply struct {
		response *http.Response
		err      error
	}
	posted := make(chan applyReply, 1)
	go func() {
		res, err := ts.Client().Post(ts.URL+"/api/update", "application/json", strings.NewReader(`{"version":"1.2.4"}`))
		posted <- applyReply{res, err}
	}()
	defer func() {
		close(release)
		reply := <-posted
		if reply.err != nil {
			t.Errorf("apply failed: %v", reply.err)
			return
		}
		defer reply.response.Body.Close()
		if reply.response.StatusCode != http.StatusOK {
			t.Errorf("apply status=%d", reply.response.StatusCode)
		}
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("install request did not reach Apply")
	}
	res, err := ts.Client().Get(ts.URL + "/api/update/progress")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got update.Progress
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || got != stub.progress {
		t.Fatalf("progress status=%d body=%+v", res.StatusCode, got)
	}
}

func TestUpdateProgressWithoutAReporterIsIdle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, updater := range []update.Checker{nil, &updateStub{}} {
		s := &Server{updater: updater}
		r := gin.New()
		r.GET("/api/update/progress", s.getUpdateProgress)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/update/progress", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != `{"stage":"idle","downloaded_bytes":0,"total_bytes":0}` {
			t.Fatalf("unsupported progress=%d %s", rec.Code, rec.Body.String())
		}
	}
}

type windowsUpdateStub struct {
	updateStub
	checks, installs int
	progress         update.Progress
}

func (*windowsUpdateStub) WindowsDesktopEnabled() bool { return true }

func (s *windowsUpdateStub) CheckWindowsDesktop(context.Context, bool) update.Result {
	s.checks++
	return s.result
}

func (s *windowsUpdateStub) Apply(ctx context.Context, version string, pids []int) error {
	if version != "1.2.4" || len(pids) != 0 {
		return fmt.Errorf("incorrect Windows install input: %s %v", version, pids)
	}
	s.installs++
	return s.updateStub.Apply(ctx, version, pids)
}

func (s *windowsUpdateStub) Progress() update.Progress { return s.progress }

func TestWindowsDesktopUpdateUsesLocalOriginAndProjectsRestart(t *testing.T) {
	base, eng := testTerminalServer(t)
	feed := &windowsUpdateStub{
		updateStub: updateStub{result: update.Result{Status: "available", Offer: &update.Offer{Version: "1.2.4"}}},
		progress:   update.Progress{Stage: "downloading", Version: "1.2.4", DownloadedBytes: 10, TotalBytes: 20},
	}
	const local = "http://127.0.0.1:8888"
	const here = "127.0.0.1:9876"
	request := func(s *Server, method, path, target, origin, addr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target+path, strings.NewReader(`{"version":"1.2.4"}`))
		req.RemoteAddr = addr
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}
	for _, mode := range []string{ModeEngine, ModeDesktop, ModeWeb} {
		s, err := New(Options{Engine: eng, Logger: base.log, Mode: mode, Updater: feed})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ target, origin, addr string }{
			{local, "https://foreign.invalid", here},
			{local, local, "192.0.2.1:1234"},
			{"http://192.0.2.2:8888", "", here},
		} {
			rec := request(s, "POST", "/api/update", tc.target, tc.origin, tc.addr)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s accepted non-local install: %d %s", mode, rec.Code, rec.Body.String())
			}
		}
		install := func(origin string) *httptest.ResponseRecorder {
			return request(s, "POST", "/api/update", local, origin, here)
		}
		check := func(path string) *httptest.ResponseRecorder {
			return request(s, "GET", path, local, "", here)
		}
		if mode == ModeWeb {
			count := feed.installs
			if rec := install(local); rec.Code != http.StatusForbidden || feed.installs != count {
				t.Fatalf("web mode admitted a Windows install: %d %s", rec.Code, rec.Body.String())
			}
			if rec := check("/api/update"); !strings.Contains(rec.Body.String(), "unsupported") {
				t.Fatalf("web mode exposed an install offer: %s", rec.Body.String())
			}
			if rec := check("/api/update/progress"); !strings.Contains(rec.Body.String(), "idle") {
				t.Fatalf("web mode exposed install progress: %s", rec.Body.String())
			}
			continue
		}
		feed.result = update.Result{Status: "available", Offer: &update.Offer{Version: "1.2.4"}}
		if rec := check("/api/update?fresh=1"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "available") ||
			rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("local check: %d %s", rec.Code, rec.Body.String())
		}
		release, err := s.HoldHostUpdate()
		if err != nil {
			t.Fatal(err)
		}
		rec := install(local)
		release()
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "update_busy") {
			t.Fatalf("phone reservation bypassed: %d %s", rec.Code, rec.Body.String())
		}
		feed.err = io.ErrUnexpectedEOF
		if rec := install(local); rec.Code != http.StatusConflict {
			t.Fatalf("install error: %d %s", rec.Code, rec.Body.String())
		}
		feed.err = nil
		if rec := install(""); rec.Code != http.StatusOK ||
			!strings.Contains(rec.Body.String(), `"restart_version":"1.2.4"`) {
			t.Fatalf("local retry: %d %s", rec.Code, rec.Body.String())
		}
		feed.result = update.Result{Status: "pending", RestartVersion: "1.2.4"}
		feed.progress = update.Progress{Stage: "pending", Version: "1.2.4", RestartVersion: "1.2.4"}
		for _, path := range []string{"/api/update", "/api/update/progress"} {
			if rec := check(path); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pending"`) ||
				!strings.Contains(rec.Body.String(), `"restart_version":"1.2.4"`) {
				t.Fatalf("restart readback from %s: %d %s", path, rec.Code, rec.Body.String())
			}
		}
	}
	if feed.installs != 4 || feed.checks != 4 {
		t.Fatalf("unexpected calls crossed the local boundary: installs=%d checks=%d", feed.installs, feed.checks)
	}
}
