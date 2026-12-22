package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsDesktopRequiresItsOwnVerifiedOffer(t *testing.T) {
	f := newWindowsFixture(t, "arm64")
	s := f.service
	opts := f.options(t, s)
	if !s.WindowsDesktopEnabled() {
		t.Fatal("installed Windows engine did not bind its desktop updater")
	}
	if got := opts.Check(t.Context(), true); got.Status != "available" || !got.Offer.DownloadOnly {
		t.Fatal(got)
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, errWindowsOffer) {
		t.Fatalf("phone check authorized a desktop install: %v", err)
	}
	digest := f.doc.Assets[0].Digest
	f.doc.Assets[0].Digest = ""
	if got := s.CheckWindowsDesktop(t.Context(), true); got.Status != "available" || !got.Offer.DownloadOnly {
		t.Fatalf("lost manual download for an old release: %+v", got)
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, errWindowsOffer) {
		t.Fatal(err)
	}
	f.doc.Assets[0].Digest = digest
	if got := s.CheckWindowsDesktop(t.Context(), true); got.Status != "available" || got.Offer.DownloadOnly {
		t.Fatalf("no in-app offer: %+v", got)
	}
	if err := s.Apply(t.Context(), "1.2.5", nil); !errors.Is(err, errWindowsOffer) {
		t.Fatal(err)
	}
	f.doc.Assets[0].Digest = "sha256:" + strings.Repeat("b", 64)
	if got := s.CheckWindowsDesktop(t.Context(), true); got.Status != "error" {
		t.Fatalf("silently reauthorized different bytes for the confirmed version: %+v", got)
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, errWindowsOffer) || f.downloads.Load() != 0 {
		t.Fatalf("installed bytes other than those offered: %v", err)
	}
	checkWindowsBytes(t, f.exe, f.original)
}

func TestWindowsDesktopSharesInstallerAndRetries(t *testing.T) {
	f := newWindowsFixture(t, "amd64")
	s := f.service
	now := time.Now()
	s.Now = func() time.Time { return now }
	phone, phoneJob := f.installJob(t)
	other := &Service{OS: s.OS, Arch: s.Arch, Current: s.Current, DataDir: t.TempDir(), Exe: s.Exe, Fetch: s.Fetch}
	f.options(t, other)
	for _, svc := range []*Service{s, other} {
		if got := svc.CheckWindowsDesktop(t.Context(), true); got.Status != "available" || got.Offer.DownloadOnly {
			t.Fatal(got)
		}
	}
	fetch := s.Fetch
	read, write := io.Pipe()
	t.Cleanup(func() { _ = write.Close(); _ = read.Close() })
	failed := false
	s.Fetch = func(ctx context.Context, url string) (*http.Response, error) {
		if url != f.doc.Assets[0].URL {
			return fetch(ctx, url)
		}
		if !failed {
			failed = true
			return &http.Response{StatusCode: 503, Status: "503 Test unavailable", Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		response, err := fetch(ctx, url)
		if err != nil {
			return nil, err
		}
		_ = response.Body.Close()
		response.Body = read
		return response, nil
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); err == nil || !strings.Contains(err.Error(), "503") || s.Progress().Stage != "error" {
		t.Fatalf("failed download had no retry state: %v %+v", err, s.Progress())
	}
	if _, err := os.Stat(s.windowsDesktopReceipt()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("download created a desktop restart receipt: %v", err)
	}
	entered, resume := make(chan struct{}), make(chan struct{})
	launch := s.Open
	s.Open = func(path string) error {
		close(entered)
		<-resume
		return launch(path)
	}
	done := make(chan error, 1)
	go func() { done <- s.Apply(t.Context(), "1.2.4", nil) }()
	half := len(f.archive) / 2
	sent := make(chan error, 1)
	go func() {
		_, err := write.Write(f.archive[:half])
		sent <- err
	}()
	select {
	case err := <-sent:
		if err != nil {
			close(resume)
			<-done
			t.Fatal(err)
		}
	case err := <-done:
		t.Fatalf("retry failed before receiving installer bytes: %v", err)
	case <-time.After(5 * time.Second):
		_ = write.Close()
		close(resume)
		<-done
		t.Fatal("retry did not begin download")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		p := s.Progress()
		if p.Stage == "downloading" && p.DownloadedBytes == int64(half) && p.TotalBytes == int64(len(f.archive)) {
			break
		}
		if time.Now().After(deadline) {
			_ = write.Close()
			close(resume)
			<-done
			t.Fatalf("missing real download progress: %+v", p)
		}
		time.Sleep(time.Millisecond)
	}
	_, err := write.Write(f.archive[half:])
	_ = write.Close()
	if err != nil {
		close(resume)
		<-done
		t.Fatal(err)
	}
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("retry did not reach launch: %v", err)
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("retry did not reach launch")
	}
	duplicate := s.Apply(t.Context(), "1.2.4", nil)
	fromPhone := phone.Install(t.Context(), phoneJob)
	fromOtherDir := other.Apply(t.Context(), "1.2.4", nil)
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{duplicate, fromPhone, fromOtherDir} {
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("overlapping install bypassed the common lock: %v", err)
		}
	}
	if p := s.Progress(); p.Stage != "restarting" || p.DownloadedBytes != int64(len(f.archive)) || p.TotalBytes != p.DownloadedBytes ||
		f.downloads.Load() != 1 || f.opened.Load() != 1 {
		t.Fatalf("wrong launch or progress: %+v", p)
	}
	now = now.Add(time.Minute - time.Nanosecond)
	if got := s.CheckWindowsDesktop(t.Context(), false); got.Status != "restarting" || got.RestartVersion != "1.2.4" || got.Offer != nil {
		t.Fatalf("reloaded window lost its running restart: %+v", got)
	}
	now = now.Add(time.Nanosecond)
	if p := s.Progress(); p.Stage != "pending" || p.RestartVersion != "1.2.4" || p.Error != "" {
		t.Fatalf("expected manual reopen after the restart budget: %+v", p)
	}
	if got := s.CheckWindowsDesktop(t.Context(), true); got.Status != "pending" || got.RestartVersion != "1.2.4" || got.Offer != nil {
		t.Fatalf("fresh check after expiry should report recovery without a new offer: %+v", got)
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, ErrBusy) || f.downloads.Load() != 1 || f.opened.Load() != 1 {
		t.Fatalf("restart observation restarted installation: %v", err)
	}
	pending, err := readHostJob(s.windowsDesktopReceipt())
	if err != nil {
		t.Fatal(err)
	}
	backup := s.windows.backup(pending.info.OperationID)
	checkWindowsBytes(t, backup, f.original)
	checkWindowsBytes(t, f.exe, f.next)
	expected := f.exe + ".expected"
	if err := os.Rename(f.exe, expected); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.exe, f.next, 0700); err != nil {
		t.Fatal(err)
	}
	if got := s.CheckWindowsDesktop(t.Context(), false); got.Status != "pending" || got.Message == "" {
		t.Fatalf("a different image should not receive the verified reopen instruction: %+v", got)
	}
	if err := os.Remove(f.exe); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(expected, f.exe); err != nil {
		t.Fatal(err)
	}
	s.install.Unlock()
	s.install = nil

	otherImage := filepath.Join(t.TempDir(), "zwai.exe")
	if err := os.WriteFile(otherImage, f.next, 0700); err != nil {
		t.Fatal(err)
	}
	wrong := f.nextEngine(otherImage)
	f.options(t, wrong)
	if err := wrong.ReconcileWindowsDesktop(); err != nil {
		t.Fatal(err)
	}
	checkWindowsBytes(t, backup, f.original)
	next := f.nextEngine(f.exe)
	f.options(t, next)
	f.ready.Store(false)
	if err := next.ReconcileWindowsDesktop(); err != nil {
		t.Fatal(err)
	}
	checkWindowsBytes(t, backup, f.original)
	f.ready.Store(true)
	if err := next.ReconcileWindowsDesktop(); err != nil {
		t.Fatal(err)
	}
	completed, err := readHostJob(s.windowsDesktopReceipt())
	if err != nil || completed.info.Stage != "completed" || completed.info.OperationID != pending.info.OperationID {
		t.Fatalf("replacement did not complete the same receipt: %+v %v", completed, err)
	}
	if _, err := os.Stat(backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("verified replacement left its backup: %v", err)
	}
}
