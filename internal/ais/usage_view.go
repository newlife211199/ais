package ais

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

func (a *app) usageColorEnabled() bool {
	if runtime.GOOS == "windows" || menuEnvHas(a.env, "NO_COLOR") || envValue(a.env, "TERM") == "" || envValue(a.env, "TERM") == "dumb" {
		return false
	}
	out, ok := a.out.(*os.File)
	if !ok {
		return false
	}
	info, err := out.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func usageGroupLabel(name string) string {
	switch name {
	case "Gemini Models":
		return "Gemini"
	case "Claude and GPT models":
		return "Claude / GPT"
	}
	if len([]rune(name)) > 12 {
		return string([]rune(name)[:11]) + "…"
	}
	return name
}

func usageBucketFor(group quotaGroup, window string) *quotaBucket {
	for i := range group.Buckets {
		if group.Buckets[i].Window == window {
			return &group.Buckets[i]
		}
	}
	return nil
}

const usageCellWidth = 25

func usageBarFilled(fraction float64) int {
	if fraction <= 0 {
		return 0
	}
	if fraction >= 1 {
		return 10
	}
	filled := int(fraction*10 + 0.5)
	if filled < 1 {
		return 1
	}
	if filled > 9 {
		return 9
	}
	return filled
}

func usageProgressBar(fraction float64, code string, colored bool) string {
	filled := usageBarFilled(fraction)
	empty := 10 - filled
	var b strings.Builder
	if filled > 0 {
		b.WriteString(menuPaint(colored, code, strings.Repeat("█", filled)))
	}
	if empty > 0 {
		b.WriteString(menuPaint(colored, "2", strings.Repeat("░", empty)))
	}
	return b.String()
}

func usageSeparator(colored bool) string {
	return "  " + menuPaint(colored, "2", strings.Repeat("─", 74)) + "\n"
}

func usageCell(bucket *quotaBucket, colored bool, now time.Time, padded bool) string {
	if bucket == nil {
		cell := menuPaint(colored, "2", "—")
		if padded {
			cell += strings.Repeat(" ", usageCellWidth-1)
		}
		return cell
	}
	reset := "—"
	if !bucket.ResetTime.IsZero() {
		local := bucket.ResetTime.In(now.Location())
		switch {
		case local.Year() == now.Year() && local.YearDay() == now.YearDay():
			reset = local.Format("15:04")
		case local.Year() == now.Year():
			reset = local.Format("01/02 15:04")
		default:
			reset = local.Format("01/02/06 15:04")
		}
	}
	code := "32"
	if bucket.RemainingFraction < 0.2 {
		code = "31"
	} else if bucket.RemainingFraction < 0.5 {
		code = "33"
	}
	pct := fmt.Sprintf("%5.1f%%", bucket.RemainingFraction*100)
	cell := usageProgressBar(bucket.RemainingFraction, code, colored) + " " + menuPaint(colored, code, pct) + " " + menuPaint(colored, "2", reset)
	visibleWidth := 10 + 1 + len([]rune(pct)) + 1 + len([]rune(reset))
	if padded && visibleWidth < usageCellWidth {
		cell += strings.Repeat(" ", usageCellWidth-visibleWidth)
	}
	return cell
}

type usageTarget struct {
	name   string
	active bool
	probe  func() ([]quotaGroup, error)
}

type usageResult struct {
	done   bool
	groups []quotaGroup
	err    error
}

func usageAccountHeader(name string, active, colored bool) string {
	account := name
	if active {
		account += " *"
	}
	accountCode := "1"
	if active {
		accountCode = "1;32"
	}
	return "  " + menuPaint(colored, accountCode, account) + "\n"
}

func usageProfilePendingRows(name string, active, colored bool) string {
	return usageAccountHeader(name, active, colored) + "    " + menuPaint(colored, "2", "checking...") + "\n"
}

func usageProfileRows(name string, active bool, groups []quotaGroup, colored bool, now time.Time) string {
	var b strings.Builder
	b.WriteString(usageAccountHeader(name, active, colored))
	if len(groups) == 0 {
		fmt.Fprintf(&b, "    %s\n", menuPaint(colored, "31", "unavailable  ·  run ais doctor"))
		return b.String()
	}
	for _, group := range groups {
		fmt.Fprintf(&b, "    %-12s  %s  %s\n",
			usageGroupLabel(group.Name),
			usageCell(usageBucketFor(group, "5h"), colored, now, true),
			usageCell(usageBucketFor(group, "weekly"), colored, now, false))
	}
	return b.String()
}

func writeUsageSection(b *strings.Builder, title, colorCode string, targets []usageTarget, results []usageResult, colored bool, now time.Time) {
	fmt.Fprintf(b, "\n%s  %d accounts  %s\n", menuPaint(colored, colorCode, title), len(targets), menuPaint(colored, "2", "* active"))
	b.WriteString(menuPaint(colored, "1", "  ACCOUNT / MODEL   5H LEFT / RESET            WEEK LEFT / RESET") + "\n")
	if len(targets) == 0 {
		b.WriteString("  No registered accounts\n")
		return
	}
	for i, target := range targets {
		if i > 0 {
			b.WriteString(usageSeparator(colored))
		}
		var res usageResult
		if i < len(results) {
			res = results[i]
		}
		switch {
		case !res.done:
			b.WriteString(usageProfilePendingRows(target.name, target.active, colored))
		case res.err != nil:
			b.WriteString(usageProfileRows(target.name, target.active, nil, colored, now))
		default:
			b.WriteString(usageProfileRows(target.name, target.active, res.groups, colored, now))
		}
	}
}

func renderUsageDocument(started time.Time, colored bool, agyTargets []usageTarget, agyResults []usageResult, codexTargets []usageTarget, codexResults []usageResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", menuPaint(colored, "1;34", "AIS  USAGE"), menuPaint(colored, "2", started.Format("02 Jan 15:04 MST")))
	writeUsageSection(&b, "ANTIGRAVITY", "1;35", agyTargets, agyResults, colored, started)
	if len(codexTargets) > 0 {
		writeUsageSection(&b, "CODEX", "1;36", codexTargets, codexResults, colored, started)
	}
	b.WriteString("\n" + menuPaint(colored, "1;34", "OTHER PROVIDERS"))
	if len(codexTargets) == 0 {
		b.WriteString("\n  CODEX        unavailable  ·  check /status or Settings > Usage")
	}
	b.WriteString("\n  CLAUDE CODE  unavailable  ·  sign in, then /usage\n  OTHER AI     unavailable  ·  no usage adapter\n")
	b.WriteString(menuPaint(colored, "2", "  — = reset time not reported · quotas are provider-specific") + "\n")
	return b.String()
}

func writeUsageProgressSection(b *strings.Builder, title, colorCode string, targets []usageTarget, results []usageResult, colored bool) {
	if len(targets) == 0 {
		return
	}
	doneCount := 0
	for i := range targets {
		if i < len(results) && results[i].done {
			doneCount++
		}
	}
	fmt.Fprintf(b, "\n%s  %d/%d\n", menuPaint(colored, colorCode, title), doneCount, len(targets))
	for i, target := range targets {
		name := target.name
		if target.active {
			name += " *"
		}
		status := menuPaint(colored, "2", "checking...")
		if i < len(results) && results[i].done {
			if results[i].err != nil {
				status = menuPaint(colored, "31", "unavailable")
			} else {
				status = menuPaint(colored, "32", "done")
			}
		}
		fmt.Fprintf(b, "  %-24s  %s\n", name, status)
	}
}

func renderUsageProgress(started time.Time, colored bool, agyTargets []usageTarget, agyResults []usageResult, codexTargets []usageTarget, codexResults []usageResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", menuPaint(colored, "1;34", "AIS  USAGE"), menuPaint(colored, "2", started.Format("02 Jan 15:04 MST")))
	writeUsageProgressSection(&b, "ANTIGRAVITY", "1;35", agyTargets, agyResults, colored)
	writeUsageProgressSection(&b, "CODEX", "1;36", codexTargets, codexResults, colored)
	return b.String()
}
