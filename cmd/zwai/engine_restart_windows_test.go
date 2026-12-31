package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/windows"
)

// Restrict only the private child. Keep the parent's original process handle
// for cleanup, even when the test denies subsequent opens.
func restrictHolder(pid int, rights string) error {
	return limitHolderAccess(pid, rights, "")
}

func limitHolderAccess(pid int, rights, extra string) error {
	h, err := windows.OpenProcess(windows.WRITE_DAC, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;" + rights + ";;;" + user.User.Sid.String() + ")" + extra)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func TestWindowsHandoffReservesStopBeforeFreezingWork(t *testing.T) {
	for _, tc := range []struct {
		name, rights string
		deny, change bool
	}{
		{"terminate and wait only", "0x100001", false, false},
		{"cannot terminate", "0x100000", true, false},
		{"access changes during checkpoint", "GA", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			pid := startLeaseHolder(t, dir).Process.Pid
			if err := restrictHolder(pid, tc.rights); err != nil {
				t.Fatal(err)
			}
			if !tc.change {
				p, err := os.FindProcess(pid)
				if err == nil {
					p.Release()
					t.Fatal("fixture did not restrict process query")
				}
				if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
					t.Fatal(err)
				}
			}
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if !lease.Busy(dir) {
					t.Error("holder stopped before acknowledgement")
				}
				if tc.change {
					if err := restrictHolder(pid, "0x100000"); err != nil {
						t.Error(err)
						w.WriteHeader(500)
						return
					}
				}
				_, _ = w.Write([]byte(`{"stage":"ready","ready":true}`))
			}))
			defer srv.Close()
			err := replaceEngine(t.Context(), lease.Record{PID: pid, URL: srv.URL})
			if tc.deny {
				if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || calls.Load() != 0 || !lease.Busy(dir) {
					t.Fatalf("denied stop: err=%v requests=%d busy=%v", err, calls.Load(), lease.Busy(dir))
				}
			} else if err != nil || calls.Load() != 1 || lease.Busy(dir) {
				t.Fatalf("handoff: err=%v requests=%d busy=%v", err, calls.Load(), lease.Busy(dir))
			}
		})
	}
}
