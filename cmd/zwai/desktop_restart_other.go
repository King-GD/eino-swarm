//go:build !windows

package main

import "github.com/LubyRuffy/eino-swarm/internal/lease"

func runWindowsStopHelper([]string) int { return 1 }

func desktopReplacer(_, _ string) engineReplacer { return replaceEngine }

func listenForRestartExit(lease.Record) (func() bool, func()) { return nil, func() {} }
