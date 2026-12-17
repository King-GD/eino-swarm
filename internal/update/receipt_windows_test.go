package update

import (
	"io"
	"os"
	"strings"
	"testing"
	"unsafe"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"golang.org/x/sys/windows"
)

func TestWindowsHostReceiptIsPrivateAndPublishesOverAnActiveReader(t *testing.T) {
	dir := t.TempDir()
	path, err := hostJobPath(dir, firstHostOperation)
	if err != nil {
		t.Fatal(err)
	}
	job := &HostJob{path: path, info: HostUpdate{OperationID: firstHostOperation, Version: "1.2.4"}}
	if err := job.SetStage("checking"); err != nil {
		t.Fatal(err)
	}
	reader, err := atomicfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := job.SetStage("downloading"); err != nil {
		t.Fatal(err)
	}
	old, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(old), "checking") {
		t.Fatalf("interrupted prior reader: %s, %v", old, err)
	}
	current, err := OpenHostJob(dir, firstHostOperation)
	if err != nil || current.Snapshot().Stage != "downloading" {
		t.Fatalf("new record: %+v, %v", current, err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatalf("not a single-user DACL: %v, %v", acl, err)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(acl, 0, &ace); err != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(user.User.Sid) {
		t.Fatalf("unexpected receipt permissions: %+v, %v", ace, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
