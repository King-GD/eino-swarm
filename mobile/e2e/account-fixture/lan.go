package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func seedLANTasks(eng *engine.Engine, threadID string) error {
	goal := strings.Repeat("记录任务检查结果、等待状态和交付进度。", 250)
	if err := eng.Store().UpdateThread(threadID, map[string]any{"goal": goal}); err != nil {
		return err
	}
	if err := eng.Store().AppendEvent(&store.Event{
		ThreadID: threadID, Kind: "user_message", Text: "LAN transcript receipt",
	}); err != nil {
		return err
	}
	results := filepath.Join(eng.TaskFileDir(threadID), "results")
	if err := os.MkdirAll(results, 0o700); err != nil {
		return err
	}
	file := strings.Repeat("abcdefghijklmnopqrstuvwxyz0123456789\n", 2100) + "LAN final file line"
	if err := os.WriteFile(filepath.Join(results, "lan-measurement.txt"), []byte(file), 0o600); err != nil {
		return err
	}
	full, err := eng.CreateThread("LAN near-limit conversation", "", "")
	if err != nil {
		return err
	}
	if err := eng.Store().UpdateThread(full.ID, map[string]any{"goal": strings.Repeat("g", 63_000)}); err != nil {
		return err
	}
	if err := eng.Store().AppendEvent(&store.Event{
		ThreadID: full.ID, Kind: "user_message", Text: "LAN near-limit receipt",
	}); err != nil {
		return err
	}
	for i := 0; i < 12; i++ {
		project, err := eng.CreateProject(fmt.Sprintf("LAN project %02d", i), "", "", true)
		if err != nil {
			return err
		}
		for j := 0; j < 5; j++ {
			title := fmt.Sprintf("任务 %02d %s", j, strings.Repeat("整理本周的任务状态", 3))
			if _, err := eng.CreateThread(title, "", project.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
