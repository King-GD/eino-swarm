package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/windows"
)

// No admin token, process rights or privileged child are passed back to the
// launcher. The three anonymous events carry only ready, commit and abort.
type stopConsent struct {
	ready, commit, abort, helper windows.Handle
}

func (c *stopConsent) close() {
	if c.helper != 0 {
		windows.SetEvent(c.abort)
		windows.WaitForSingleObject(c.helper, 5000)
		windows.CloseHandle(c.helper)
	}
	for _, h := range []windows.Handle{c.ready, c.commit, c.abort} {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
}

// SHELLEXECUTEINFOW uses pointer-sized fields on both shipped architectures.
type shellExecuteInfo struct {
	size, mask                        uint32
	owner                             windows.Handle
	verb, file, parameters, directory *uint16
	show                              int32
	instance                          windows.Handle
	idList                            uintptr
	class                             *uint16
	classKey                          windows.Handle
	hotkey                            uint32
	icon, process                     windows.Handle
}

var executeElevated = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func (c *stopConsent) start(pin windows.Handle, pid int, dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, h := range []*windows.Handle{&c.ready, &c.commit, &c.abort} {
		*h, err = windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return err
		}
	}
	args := []string{"_windows-stop-engine", strconv.Itoa(os.Getpid()), strconv.Itoa(pid)}
	for _, h := range []windows.Handle{pin, c.ready, c.commit, c.abort} {
		args = append(args, strconv.FormatUint(uint64(h), 10))
	}
	// The helper compares this argument to the pinned engine's command line.
	// It never opens a data directory, configuration or URL.
	args = append(args, dir)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return err
	}
	defer windows.CoUninitialize()
	info := shellExecuteInfo{
		mask:       0x40 | 0x100 | 0x400, // SEE_MASK_NOCLOSEPROCESS | NOASYNC | FLAG_NO_UI
		verb:       windows.StringToUTF16Ptr("runas"),
		file:       windows.StringToUTF16Ptr(exe),
		parameters: windows.StringToUTF16Ptr(windows.ComposeCommandLine(args)),
	}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, callErr := executeElevated.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return callErr
	}
	if info.process == 0 {
		return windows.ERROR_INVALID_HANDLE
	}
	c.helper = info.process
	return nil
}

func (c *stopConsent) await(ctx context.Context, ready bool) error {
	handles := []windows.Handle{c.helper}
	if ready {
		handles = append(handles, c.ready)
	}
	until := time.Now().Add(15 * time.Second)
	for time.Now().Before(until) {
		if err := engineContextError(ctx); err != nil {
			return err
		}
		state, err := windows.WaitForMultipleObjects(handles, false, 100)
		if err != nil {
			return err
		}
		switch state {
		case windows.WAIT_OBJECT_0 + 1:
			return nil
		case windows.WAIT_OBJECT_0:
			var code uint32
			if err := windows.GetExitCodeProcess(c.helper, &code); err != nil {
				return err
			}
			if ready || code != 0 {
				return fmt.Errorf("Windows stop helper exited with status %d", code)
			}
			return nil
		}
	}
	return context.DeadlineExceeded
}

func samePublishedEngine(dir string, rec lease.Record) error {
	current, err := lease.Published(dir)
	if err != nil {
		return err
	}
	if !sameLeaseHolder(current, rec) || current.URL != rec.URL || current.Mock != rec.Mock {
		return errHolderChanged
	}
	return nil
}

var errHolderChanged = errors.New("Windows restart holder changed")

// Reserve permission before freezing legacy work. A refusal or identity
// change during the UAC dialog cannot commit a stop or strand that holder.
func consentToStop(ctx context.Context, dir string, rec lease.Record, pin windows.Handle, acked *bool) error {
	var c stopConsent
	defer c.close()
	if err := c.start(pin, rec.PID, dir); err != nil {
		return err
	}
	if err := c.await(ctx, true); err != nil {
		return err
	}
	if err := samePublishedEngine(dir, rec); err != nil {
		return err
	}
	stop := func() error {
		*acked = true
		if err := samePublishedEngine(dir, rec); err != nil {
			return err
		}
		if err := engineContextError(ctx); err != nil {
			return err
		}
		if err := windows.SetEvent(c.commit); err != nil {
			return err
		}
		if err := c.await(ctx, false); err != nil {
			return err
		}
		forgetConfirmedExit(dir, rec)
		return nil
	}
	if *acked {
		return stop()
	}
	handoff, cancel := context.WithTimeout(ctx, restartBudget)
	defer cancel()
	return handoffBeforeStop(handoff, rec, stop)
}

// The helper observed exit on the pinned object. Other handles may keep
// the PID accessible to the kernel while the ordinary launcher still lacks
// SYNCHRONIZE. Retire only this record, under the normal writer lock.
func forgetConfirmedExit(dir string, rec lease.Record) {
	hold, err := lease.Acquire(dir)
	if err != nil {
		return
	}
	if samePublishedEngine(dir, rec) != nil {
		hold.Unlock()
		return
	}
	hold.Release()
}
