// Command lintguard checks working files, including new files before git add.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

func main() {
	os.Exit(run(os.Stderr))
}

func run(out io.Writer) int {
	paths, err := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*.go", "*.ts", "*.tsx").Output()
	if err != nil {
		fmt.Fprintln(out, "git ls-files:", err)
		return 1
	}
	code := 0
	for _, path := range strings.Split(string(paths), "\x00") {
		if path == "" || excluded(path) {
			continue
		}
		n, err := fileLines(path)
		if err != nil {
			fmt.Fprintln(out, err)
			return 1
		}
		if level := severity(n); level != "" {
			fmt.Fprintf(out, "%s: %s: %d lines (limit 1000)\n", level, path, n)
			if level == "error" {
				code = 1
			}
		}
	}
	return code
}

func fileLines(path string) (int, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) { // unstaged deletion
		return 0, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return 0, err
	}
	data, err := os.ReadFile(path)
	return lines(data), err
}

func excluded(path string) bool {
	for _, part := range strings.Split(path, "/") {
		switch part {
		case "vendor", "node_modules", "Pods", "build", "dist", "coverage", "playwright-report", "test-results":
			return true
		}
	}
	return false
}

func lines(data []byte) int {
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func severity(n int) string {
	switch {
	case n > 1000:
		return "error"
	case n >= 900:
		return "warning"
	default:
		return ""
	}
}
