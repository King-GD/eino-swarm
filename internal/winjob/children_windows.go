package winjob

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// JOBOBJECT_BASIC_PROCESS_ID_LIST contains two DWORD counts followed by
// ULONG_PTR entries. The number of children can change between queries.
func jobPIDs(job windows.Handle, capacity int) ([]uintptr, error) {
	const word = int(unsafe.Sizeof(uintptr(0)))
	const header = 8 / word
	for {
		buf := make([]uintptr, header+capacity)
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
			uintptr(unsafe.Pointer(&buf[0])), uint32(len(buf)*word), nil)
		counts := *(*[2]uint32)(unsafe.Pointer(&buf[0]))
		if errors.Is(err, windows.ERROR_MORE_DATA) || err == nil && counts[1] < counts[0] {
			capacity = max(capacity*2, int(counts[0]))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list command processes: %w", err)
		}
		return buf[header : header+int(counts[1])], nil
	}
}

// Only the job is terminated. Handles opened by PID have wait access only.
// The direct process already has a handle and is joined by cmd.Wait.
func (sys jobSystem) watchProcesses(job windows.Handle, parent uint32) ([]windows.Handle, error) {
	pids, err := jobPIDs(job, 16)
	var handles []windows.Handle
	for _, pid := range pids {
		if uint32(pid) == parent {
			continue
		}
		h, openErr := sys.openProcess(windows.SYNCHRONIZE, false, uint32(pid))
		switch {
		case openErr == nil:
			handles = append(handles, h)
		case !errors.Is(openErr, windows.ERROR_INVALID_PARAMETER):
			err = errors.Join(err, fmt.Errorf("observe command process %d: %w", pid, openErr))
		}
	}
	return handles, err
}

func waitProcesses(handles []windows.Handle) error {
	// A recycled PID must never turn an observation into an indefinite
	// wait. Share one budget and fail closed on incomplete cleanup.
	deadline := time.Now().Add(5 * time.Second)
	var err error
	for _, h := range handles {
		left := max(time.Until(deadline).Milliseconds(), 0)
		state, waitErr := windows.WaitForSingleObject(h, uint32(left))
		_ = windows.CloseHandle(h)
		if waitErr != nil {
			err = errors.Join(err, fmt.Errorf("wait for command process: %w", waitErr))
		} else if state != windows.WAIT_OBJECT_0 {
			err = errors.Join(err, fmt.Errorf("command process did not exit: wait status %d", state))
		}
	}
	return err
}
