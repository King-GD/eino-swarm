//go:build windows

package update

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Exercise both the staged --version process and CreateProcess at the final
// installation path through Apply. A fake launch cannot detect share conflicts.
func TestWindowsProtectedExecutableStartsForVersionProbeAndPublication(t *testing.T) {
	const program = `package main
import ("fmt"; "os"; "path/filepath"; "strings")
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("zwai 1.2.4")
		return
	}
	if len(os.Args) != 5 || os.Args[1] != "desktop" || os.Args[2] != "--data-dir" || os.Args[4] != "--mock" {
		os.Exit(2)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(3)
	}
	if err := os.WriteFile(filepath.Join(os.Args[3], "started.txt"), []byte(strings.Join(append([]string{exe}, os.Args[1:]...), "\n")), 0600); err != nil {
		os.Exit(4)
	}
}
`
	buildDir := t.TempDir()
	src := filepath.Join(buildDir, "fixture.go")
	if err := os.WriteFile(src, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(buildDir, "fixture.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-ldflags=-H=windowsgui", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("build Windows process fixture: %v\n%s", err, out)
	}
	next, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	f := newWindowsFixture(t, runtime.GOARCH)
	f.next = next
	f.archive = windowsArchive(t, next, 0755, "zwai.exe")
	f.doc.Assets[0].Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.archive))
	f.service.verifyWindowsVersion = nil
	f.service.Open = nil
	f.options(t, f.service)
	if got := f.service.CheckWindowsDesktop(t.Context(), true); got.Status != "available" || got.Offer.DownloadOnly {
		t.Fatal(got)
	}
	if err := f.service.Apply(t.Context(), "1.2.4", nil); err != nil {
		t.Fatal(err)
	}
	want := "desktop\n--data-dir\n" + f.service.DataDir + "\n--mock"
	deadline := time.Now().Add(30 * time.Second)
	started := filepath.Join(f.service.DataDir, "started.txt")
	for {
		body, err := os.ReadFile(started)
		if err == nil && string(body) == f.exe+"\n"+want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("installed executable did not run with the original launch arguments: %q %v", body, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	checkWindowsBytes(t, f.exe, next)
}
