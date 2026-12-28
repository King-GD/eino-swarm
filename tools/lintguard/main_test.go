package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLineLimit(t *testing.T) {
	for n, want := range map[int]string{899: "", 900: "warning", 1000: "warning", 1001: "error"} {
		for _, end := range []string{"", "\n"} {
			if got := lines([]byte(strings.Repeat("x\n", n-1) + "x" + end)); got != n || severity(got) != want {
				t.Errorf("got %d lines (%q), want %d (%q) with ending %q", got, severity(got), n, want, end)
			}
		}
	}
}

func TestPhysicalLines(t *testing.T) {
	for input, want := range map[string]int{"": 0, "\n": 1, "// comment\r\n\r\ncode": 3} {
		if got := lines([]byte(input)); got != want {
			t.Errorf("lines(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestExcludedDirectories(t *testing.T) {
	for _, dir := range []string{"vendor", "node_modules", "Pods", "build", "dist", "coverage", "playwright-report", "test-results"} {
		if !excluded("app/"+dir+"/file.ts") || excluded("app/"+dir+"-source/file.ts") {
			t.Errorf("wrong directory match for %q", dir)
		}
	}
}

func TestWorkingTree(t *testing.T) {
	// Do not inherit another worktree or index when invoked from Git.
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "GIT_") {
			t.Setenv(key, value)
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Chdir(t.TempDir())
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	var out strings.Builder
	if code := run(&out); code != 1 || !strings.Contains(out.String(), "git ls-files:") {
		t.Fatalf("outside repository: exit %d, output %q", code, out.String())
	}
	git := func(args ...string) {
		t.Helper()
		if output, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("tracked_test.go", "")
	write("deleted.ts", "")
	write("directory.ts", "")
	git("add", "tracked_test.go", "deleted.ts", "directory.ts")
	for _, path := range []string{"deleted.ts", "directory.ts"} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	write("directory.ts/child.txt", "")
	write(".gitignore", "ignored.ts\ntracked_test.go\n")
	large := strings.Repeat("// x\n", 1000) + "// end"
	write("ignored.ts", large)
	write("dist/generated.tsx", large)
	write("other.js", large)
	write("tracked_test.go", strings.Repeat("\n", 900))
	write("new file.tsx", strings.Repeat("\n", 1000))

	check := func(wantCode int, want ...string) {
		t.Helper()
		out.Reset()
		code := run(&out)
		got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		slices.Sort(got)
		if code != wantCode || !slices.Equal(got, want) {
			t.Fatalf("exit %d, output %q; want %d, %q", code, got, wantCode, want)
		}
	}
	const warning = "warning: tracked_test.go: 900 lines (limit 1000)"
	check(0, "warning: new file.tsx: 1000 lines (limit 1000)", warning)
	write("new file.tsx", large)
	write("nested/second.ts", large+"\n// next")
	check(1, "error: nested/second.ts: 1002 lines (limit 1000)",
		"error: new file.tsx: 1001 lines (limit 1000)", warning)

	t.Run("unreadable indexed path", func(t *testing.T) {
		git("add", "nested/second.ts")
		if err := os.Remove("new file.tsx"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename("nested", "dist/saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("nested", "nested"); err != nil {
			t.Skipf("cannot create symlink loop: %v", err)
		}
		out.Reset()
		if code := run(&out); code != 1 || !strings.Contains(out.String(), "nested/second.ts") {
			t.Fatalf("unreadable path: exit %d, output %q", code, out.String())
		}
	})
}
