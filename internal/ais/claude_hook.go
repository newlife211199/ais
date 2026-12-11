package ais

import (
	"ais/core"
	"io"
	"time"
)

func (a *app) claudeStatusLineCommand() error {
	data, err := io.ReadAll(io.LimitReader(a.in, 1<<20))
	if err != nil {
		return err
	}
	groups, ok, err := core.ParseClaudeStatusLine(data, time.Now().UTC())
	if err != nil || !ok {
		return nil
	}
	root := core.EnvValue(a.env, "CLAUDE_CONFIG_DIR")
	aisHome := ""
	if a.s != nil {
		aisHome = a.s.Root
	}
	snapPath := core.ClaudeUsageSnapshotPath(root, aisHome)
	if snapPath == "" {
		return nil
	}
	_ = core.WriteClaudeUsageSnapshot(snapPath, core.ClaudeUsageSnapshot{
		Source:    "statusline",
		UpdatedAt: time.Now().UTC(),
		Groups:    groups,
	})
	return nil
}
