// Command procinventory reports only the identity fields required by
// the opt-in memory study. One kernel snapshot covers all process groups.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

type processTable func(string, ...int) ([]unix.KinfoProc, error)

func writeTable(dst io.Writer, read processTable) error {
	table, err := read("kern.proc.all")
	if err != nil {
		return err
	}
	rows := make([][5]int64, 0, len(table))
	for _, p := range table {
		start := p.Proc.P_starttime
		rows = append(rows, [5]int64{int64(p.Proc.P_pid), int64(p.Eproc.Ppid), int64(p.Eproc.Pgid), start.Sec, int64(start.Usec)})
	}
	return json.NewEncoder(dst).Encode(struct {
		PID   int        `json:"pid"`
		Count int        `json:"count"`
		Rows  [][5]int64 `json:"rows"`
	}{os.Getpid(), len(table), rows})
}

func collect(out, diagnostics io.Writer, read processTable) int {
	if err := writeTable(out, read); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

func main() { os.Exit(collect(os.Stdout, os.Stderr, unix.SysctlKinfoProcSlice)) }
