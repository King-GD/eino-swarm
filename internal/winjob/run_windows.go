// Package winjob owns a command and its descendants until exit or cancellation.
package winjob

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keep failure injection local to one command. A job setup failure must
// never resume a suspended process, even when other commands are starting.
type jobSystem struct {
	create      func(*windows.SecurityAttributes, *uint16) (windows.Handle, error)
	openProcess func(uint32, bool, uint32) (windows.Handle, error)
	assign      func(windows.Handle, windows.Handle) error
	snapshot    func(uint32, uint32) (windows.Handle, error)
	openThread  func(uint32, bool, uint32) (windows.Handle, error)
	resume      func(windows.Handle) (uint32, error)
	terminate   func(windows.Handle, uint32) error
}

var kernel = jobSystem{
	create: windows.CreateJobObject, openProcess: windows.OpenProcess,
	assign: windows.AssignProcessToJobObject, snapshot: windows.CreateToolhelp32Snapshot,
	openThread: windows.OpenThread, resume: windows.ResumeThread, terminate: windows.TerminateJobObject,
}

// Run waits for the command and its entire Job Object, including children
// that inherited the output pipes. A canceled call retains the context cause.
func Run(ctx context.Context, cmd *exec.Cmd) error {
	return kernel.run(ctx, cmd)
}

func (sys jobSystem) run(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	job, err := sys.newJob()
	if err != nil {
		return errors.Join(err, ctx.Err())
	}
	defer func() {
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
	}()

	var attrs syscall.SysProcAttr
	if cmd.SysProcAttr != nil {
		attrs = *cmd.SysProcAttr
	}
	attrs.CreationFlags |= windows.CREATE_SUSPENDED
	cmd.SysProcAttr = &attrs
	// A CommandContext watcher could cancel between Start and job assignment.
	// Own cancellation here so no child can run outside the job first.
	cmd.Cancel, cmd.WaitDelay = nil, 0
	if err := cmd.Start(); err != nil {
		return errors.Join(err, ctx.Err())
	}
	process, err := sys.openProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		return errors.Join(fmt.Errorf("open command process: %w", err), cmd.Wait(), ctx.Err())
	}
	defer windows.CloseHandle(process)
	if err := sys.assign(job, process); err != nil {
		_ = cmd.Process.Kill()
		return errors.Join(fmt.Errorf("assign command job: %w", err), cmd.Wait(), ctx.Err())
	}
	if ctx.Err() == nil {
		err = sys.resumeProcess(uint32(cmd.Process.Pid))
	}
	// Wait on the OS process handle before Cmd.Wait: a descendant can inherit
	// stdout and keep its copying goroutines open after the parent exits.
	for err == nil && ctx.Err() == nil {
		var state uint32
		state, err = windows.WaitForSingleObject(process, 25)
		if err != nil || state != uint32(windows.WAIT_TIMEOUT) {
			break
		}
	}
	// ActiveProcesses can reach zero while a child's process handle is
	// still unsignalled. Keep those handles across termination so the next
	// caller cannot start while a previous writer is still exiting.
	children, watchErr := sys.watchProcesses(job, uint32(cmd.Process.Pid))
	stopErr := sys.terminate(job, 1)
	if stopErr == nil {
		stopErr = waitJob(job)
	}
	if stopErr != nil {
		// KILL_ON_JOB_CLOSE also covers a failed explicit termination/query.
		// Keep the cleanup error instead of reporting success.
		_ = windows.CloseHandle(job)
		job = 0
	}
	return errors.Join(err, stopErr, watchErr, waitProcesses(children), cmd.Wait(), ctx.Err())
}

func (sys jobSystem) newJob() (windows.Handle, error) {
	job, err := sys.create(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create command job: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("configure command job: %w", err)
	}
	return job, nil
}

func (sys jobSystem) resumeProcess(pid uint32) error {
	snapshot, err := sys.snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("snapshot command thread: %w", err)
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	err = windows.Thread32First(snapshot, &entry)
	for ; err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := sys.openThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return fmt.Errorf("open command thread: %w", err)
		}
		defer windows.CloseHandle(thread)
		if _, err := sys.resume(thread); err != nil {
			return fmt.Errorf("resume command thread: %w", err)
		}
		return nil
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("find command thread: %w", err)
	}
	return fmt.Errorf("command process %d has no suspended thread", pid)
}

// The basic accounting layout is fixed by JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
// x/sys exposes the information class but does not define this structure.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

func waitJob(job windows.Handle) error {
	for {
		var accounting jobAccounting
		if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
			return fmt.Errorf("wait for command job: %w", err)
		}
		if accounting.ActiveProcesses == 0 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}
