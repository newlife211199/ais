package ais

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (a *app) usage(ctx context.Context) error {
	failed, err := a.usageReport(ctx)
	if err != nil {
		return err
	}
	if failed {
		return errors.New("one or more native usage checks failed")
	}
	return nil
}

func (a *app) usageReport(ctx context.Context) (bool, error) {
	st, err := a.s.Read()
	if err != nil {
		return false, err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	started := time.Now()
	colored := a.usageColorEnabled()
	agyTargets := core.AgyUsageTargets(ctx, a.s, a.env, a.selfPath(), inv.Group("agy"))
	codexTargets := core.CodexUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, inv.Group("codex"))
	claudeTargets := core.ClaudeUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, inv.Group("claude"))
	agyResults := make([]core.UsageResult, len(agyTargets))
	codexResults := make([]core.UsageResult, len(codexTargets))
	claudeResults := make([]core.UsageResult, len(claudeTargets))
	total := len(agyTargets) + len(codexTargets) + len(claudeTargets)
	if total == 0 {
		_, writeErr := fmt.Fprint(a.out, renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults))
		return false, writeErr
	}

	sem := make(chan struct{}, core.MaxUsageConcurrency)
	updates := make(chan core.UsageUpdate, total)
	launch := func(provider string, index int, target core.UsageTarget) {
		go func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			groups, probeErr := target.Probe()
			updates <- core.UsageUpdate{Provider: provider, IsCodex: provider == "codex", Index: index, Groups: groups, Err: probeErr}
		}()
	}
	for i, target := range agyTargets {
		launch("agy", i, target)
	}
	for i, target := range codexTargets {
		launch("codex", i, target)
	}
	for i, target := range claudeTargets {
		launch("claude", i, target)
	}

	view := ""
	compactProgress := false
	liveTTY := false
	if colored {
		rows, cols := terminalSize(a.out)
		initialDoc := renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults)
		docFits := (cols == 0 || cols >= 80) && (rows == 0 || strings.Count(initialDoc, "\n")+total*2 < rows)
		if docFits {
			liveTTY = true
			view = initialDoc
		} else {
			prog := renderUsageProgress(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults)
			if (cols == 0 || cols >= 40) && (rows == 0 || strings.Count(prog, "\n") < rows) {
				liveTTY = true
				compactProgress = true
				view = prog
			}
		}
		if liveTTY {
			if _, writeErr := fmt.Fprint(a.out, view); writeErr != nil {
				return false, writeErr
			}
		}
	}

	redraw := func(next string) error {
		if _, writeErr := fmt.Fprintf(a.out, "\r\x1b[%dA\x1b[0J%s", strings.Count(view, "\n"), next); writeErr != nil {
			return writeErr
		}
		view = next
		return nil
	}

	failed := false
	for range total {
		update := <-updates
		if update.Err != nil {
			failed = true
		}
		res := core.UsageResult{Done: true, Groups: update.Groups, Err: update.Err}
		switch {
		case update.Provider == "claude":
			claudeResults[update.Index] = res
		case update.Provider == "codex" || update.IsCodex:
			codexResults[update.Index] = res
		default:
			agyResults[update.Index] = res
		}
		if liveTTY {
			var next string
			if compactProgress {
				next = renderUsageProgress(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults)
			} else {
				next = renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults)
			}
			if writeErr := redraw(next); writeErr != nil {
				return false, writeErr
			}
		}
	}

	finalDoc := renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults, claudeTargets, claudeResults)
	if liveTTY {
		if compactProgress {
			if writeErr := redraw(finalDoc); writeErr != nil {
				return false, writeErr
			}
		}
	} else {
		if _, writeErr := fmt.Fprint(a.out, finalDoc); writeErr != nil {
			return false, writeErr
		}
	}
	return failed, nil
}
