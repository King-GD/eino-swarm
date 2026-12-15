package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// A process in a different group can still be an engine descendant.
// Validate parent, group and kernel birth, not just the number of processes.
func TestCollectorKeepsIdentityAndPrintsNoCommandLines(t *testing.T) {
	var raw bytes.Buffer
	var diagnostics bytes.Buffer
	if collect(&raw, &diagnostics, unix.SysctlKinfoProcSlice) != 0 || diagnostics.Len() != 0 {
		t.Fatal(diagnostics.String())
	}
	var data struct {
		PID, Count int
		Rows       [][]int64
	}
	if err := json.Unmarshal(raw.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data.Count != len(data.Rows) || data.PID != os.Getpid() {
		t.Fatal("incomplete table")
	}
	own := 0
	for _, r := range data.Rows {
		if len(r) != 5 {
			t.Fatal("unexpected fields")
		}
		if r[0] != int64(os.Getpid()) {
			continue
		}
		own++
		if r[1] != int64(os.Getppid()) || r[2] != int64(unix.Getpgrp()) || r[3] <= 0 || r[4] < 0 || r[4] >= 1000000 {
			t.Fatal("wrong identity")
		}
	}
	if own != 1 {
		t.Fatal("missing or repeated current process")
	}
}

func TestCollectorReturnsErrorsInsteadOfAnEmptyInventory(t *testing.T) {
	var raw bytes.Buffer
	failed := errors.New("unavailable")
	if err := writeTable(&raw, func(string, ...int) ([]unix.KinfoProc, error) { return nil, failed }); !errors.Is(err, failed) || raw.Len() != 0 {
		t.Fatalf("read error %v", err)
	}
	if err := writeTable(brokenOutput{}, unix.SysctlKinfoProcSlice); !errors.Is(err, os.ErrClosed) {
		t.Fatal("write failure lost", err)
	}
	if collect(brokenOutput{}, &raw, unix.SysctlKinfoProcSlice) != 1 || raw.Len() == 0 {
		t.Fatal("silent collector failure")
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, os.ErrClosed }
