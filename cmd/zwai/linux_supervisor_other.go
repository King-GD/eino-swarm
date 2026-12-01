//go:build !linux

package main

import (
	"errors"
	"io"
	"os"
)

func runLinuxHostSupervisor([]string) error {
	return errors.New("host supervision is available on Linux")
}

func runLinuxHostInstall(string, []string, io.Writer, io.Writer) error {
	return errors.New("host service installation is available on Linux")
}

func offerLinuxHostInstall(string, string, bool, <-chan os.Signal) bool { return false }

func linuxHostInstallUsage(text string) string { return text }
