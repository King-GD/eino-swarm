package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var compareObjects = windows.NewLazySystemDLL("kernelbase.dll").NewProc("CompareObjectHandles")

func stopImage(h windows.Handle) string {
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// Check the process role in addition to its kernel image path. The desktop
// shell, helper and engine are all shipped as one executable.
func matchesStopEngine(h windows.Handle, exe, dir string) bool {
	buf := make([]byte, 65536+unsafe.Sizeof(windows.NTUnicodeString{}))
	var n uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &n) != nil || n > uint32(len(buf)) || uintptr(n) < unsafe.Sizeof(windows.NTUnicodeString{}) {
		return false
	}
	line := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	off := uintptr(unsafe.Pointer(line.Buffer)) - uintptr(unsafe.Pointer(&buf[0]))
	if off > uintptr(n) || off+uintptr(line.Length) > uintptr(n) || line.Length%2 != 0 {
		return false
	}
	args, err := windows.DecomposeCommandLine(line.String())
	if err != nil || len(args) < 4 || args[1] != "engine" || args[2] != "--data-dir" || args[3] != dir || !strings.EqualFold(args[0], exe) {
		return false
	}
	image := stopImage(h)
	if strings.EqualFold(image, exe) {
		return true
	}
	// FileRenameInfoEx can move the mapped image into the NTFS deleted
	// namespace even though the installer retained a hard link. Only accept
	// that exact namespace on the installation volume, with the original
	// image name from the process snapshot and the pinned kernel object.
	return displacedImage(image, exe) && originalImageName(h, filepath.Base(exe))
}

func displacedImage(image, exe string) bool {
	volume := filepath.VolumeName(exe)
	return volume != "" && strings.EqualFold(filepath.Dir(image), filepath.Join(volume+string(filepath.Separator), "$Extend", "$Deleted"))
}

func originalImageName(h windows.Handle, name string) bool {
	pid, err := windows.GetProcessId(h)
	if err != nil {
		return false
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ProcessID == pid {
			return strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), name)
		}
	}
	return false
}

// This entry point has no desktop, update, network, or child launch path.
// The elevated process pins one matching process before indicating readiness.
func runWindowsStopHelper(args []string) int {
	if len(args) != 7 || args[6] == "" || !windows.GetCurrentProcessToken().IsElevated() {
		return 1
	}
	var ids [6]uint64
	for i := range ids {
		bits := strconv.IntSize
		if i < 2 {
			bits = 32
		}
		value, err := strconv.ParseUint(args[i], 10, bits)
		if err != nil || value == 0 {
			return 2
		}
		ids[i] = value
	}
	return serveStopRequest(ids, args[6])
}

func serveStopRequest(ids [6]uint64, dir string) int {
	pid, old := uint32(ids[0]), uint32(ids[1])
	var callerSession, targetSession uint32
	if pid == old || windows.ProcessIdToSessionId(pid, &callerSession) != nil || windows.ProcessIdToSessionId(old, &targetSession) != nil || callerSession != targetSession {
		return 3
	}
	exe, err := os.Executable()
	if err != nil {
		return 4
	}
	const observe = windows.SYNCHRONIZE | windows.PROCESS_QUERY_LIMITED_INFORMATION
	parent, err := windows.OpenProcess(observe|windows.PROCESS_DUP_HANDLE, false, pid)
	if err != nil {
		return 5
	}
	defer windows.CloseHandle(parent)
	if !strings.EqualFold(stopImage(parent), exe) {
		return 6
	}
	var handles [4]windows.Handle
	for i, raw := range ids[2:] {
		if windows.DuplicateHandle(parent, windows.Handle(raw), windows.CurrentProcess(), &handles[i], 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
			return 7
		}
		defer windows.CloseHandle(handles[i])
	}
	pin, ready, commit, abort := handles[0], handles[1], handles[2], handles[3]
	target, err := windows.OpenProcess(observe|windows.PROCESS_TERMINATE, false, old)
	if err != nil {
		return 8
	}
	defer windows.CloseHandle(target)
	if compareObjects.Find() != nil {
		return 9
	}
	same, _, _ := compareObjects.Call(uintptr(pin), uintptr(target))
	if same == 0 || !matchesStopEngine(target, exe, dir) {
		return 10
	}
	if windows.SetEvent(ready) != nil {
		return 11
	}
	// Earlier slots win simultaneous signals. The owner disappearing or
	// cancelling the checkpoint always takes priority over commit.
	state, err := windows.WaitForMultipleObjects([]windows.Handle{parent, abort, target, commit}, false, 45000)
	if err != nil || state != windows.WAIT_OBJECT_0+3 {
		return 12
	}
	if windows.TerminateProcess(target, 1) != nil {
		return 13
	}
	state, err = windows.WaitForSingleObject(target, 5000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		return 14
	}
	return 0
}
