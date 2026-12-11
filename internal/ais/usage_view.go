package ais

import (
	"ais/core"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

func (a *app) usageColorEnabled() bool {
	if runtime.GOOS == "windows" || menuEnvHas(a.env, "NO_COLOR") || core.EnvValue(a.env, "TERM") == "" || core.EnvValue(a.env, "TERM") == "dumb" {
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

func usageBucketFor(group core.QuotaGroup, window string) *core.QuotaBucket {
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

func usageResetLabel(bucket *core.QuotaBucket, now time.Time) string {
	if bucket == nil || bucket.ResetTime.IsZero() {
		return "—"
	}
	local := bucket.ResetTime.In(now.Location())
	switch {
	case local.Year() == now.Year() && local.YearDay() == now.YearDay():
		return local.Format("15:04")
	case local.Year() == now.Year():
		return local.Format("01/02 15:04")
	default:
		return local.Format("01/02/06 15:04")
	}
}

func usageQuotaColorCode(fraction float64) string {
	if fraction < 0.2 {
		return "31"
	}
	if fraction < 0.5 {
		return "33"
	}
	return "32"
}

func usageCell(bucket *core.QuotaBucket, colored bool, now time.Time, padded bool) string {
	if bucket == nil {
		cell := menuPaint(colored, "2", "—")
		if padded {
			cell += strings.Repeat(" ", usageCellWidth-1)
		}
		return cell
	}
	reset := usageResetLabel(bucket, now)
	code := usageQuotaColorCode(bucket.RemainingFraction)
	pct := fmt.Sprintf("%5.1f%%", bucket.RemainingFraction*100)
	cell := usageProgressBar(bucket.RemainingFraction, code, colored) + " " + menuPaint(colored, code, pct) + " " + menuPaint(colored, "2", reset)
	visibleWidth := 10 + 1 + len([]rune(pct)) + 1 + len([]rune(reset))
	if padded && visibleWidth < usageCellWidth {
		cell += strings.Repeat(" ", usageCellWidth-visibleWidth)
	}
	return cell
}

func usageAccountHeader(name, identity string, active, colored bool) string {
	account := name
	if active {
		account += " *"
	}
	accountCode := "1"
	if active {
		accountCode = "1;32"
	}
	line := "  " + menuPaint(colored, accountCode, account)
	if identity != "" {
		maxID := 74 - len([]rune(account))
		if maxID < 12 {
			maxID = 12
		}
		shown := identity
		if runes := []rune(shown); len(runes) > maxID {
			shown = string(runes[:maxID-1]) + "…"
		}
		line += "  " + menuPaint(colored, "2", "·  "+shown)
	}
	return line + "\n"
}

func usageProfilePendingRows(name string, active, colored bool) string {
	return usageProfilePendingRowsWithIdentity(name, "", active, colored)
}

func usageProfilePendingRowsWithIdentity(name, identity string, active, colored bool) string {
	return usageAccountHeader(name, identity, active, colored) + "    " + menuPaint(colored, "2", "checking...") + "\n"
}

func usageProfileRows(name string, active bool, groups []core.QuotaGroup, colored bool, now time.Time) string {
	return usageProfileRowsWithIdentity(name, "", active, groups, colored, now)
}

func usageProfileRowsWithIdentity(name, identity string, active bool, groups []core.QuotaGroup, colored bool, now time.Time) string {
	var b strings.Builder
	b.WriteString(usageAccountHeader(name, identity, active, colored))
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

func writeUsageSection(b *strings.Builder, title, colorCode string, targets []core.UsageTarget, results []core.UsageResult, colored bool, now time.Time) {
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
		var res core.UsageResult
		if i < len(results) {
			res = results[i]
		}
		switch {
		case !res.Done:
			b.WriteString(usageProfilePendingRowsWithIdentity(target.Name, target.Identity, target.Active, colored))
		case res.Err != nil:
			b.WriteString(usageProfileRowsWithIdentity(target.Name, target.Identity, target.Active, nil, colored, now))
		default:
			b.WriteString(usageProfileRowsWithIdentity(target.Name, target.Identity, target.Active, res.Groups, colored, now))
		}
	}
}

func renderUsageDocument(started time.Time, colored bool, agyTargets []core.UsageTarget, agyResults []core.UsageResult, codexTargets []core.UsageTarget, codexResults []core.UsageResult, claudeTargets []core.UsageTarget, claudeResults []core.UsageResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", menuPaint(colored, "1;34", "AIS  USAGE"), menuPaint(colored, "2", started.Format("02 Jan 15:04 MST")))
	writeUsageSection(&b, "ANTIGRAVITY", "1;35", agyTargets, agyResults, colored, started)
	if len(codexTargets) > 0 {
		writeUsageSection(&b, "CODEX", "1;36", codexTargets, codexResults, colored, started)
	}
	if len(claudeTargets) > 0 {
		writeUsageSection(&b, "CLAUDE CODE", "1;33", claudeTargets, claudeResults, colored, started)
	}
	b.WriteString("\n" + menuPaint(colored, "1;34", "OTHER PROVIDERS"))
	if len(codexTargets) == 0 {
		b.WriteString("\n  CODEX        unavailable  ·  check /status or Settings > Usage")
	}
	if len(claudeTargets) == 0 {
		b.WriteString("\n  CLAUDE CODE  unavailable  ·  sign in, then /usage")
	}
	b.WriteString("\n  OTHER AI     unavailable  ·  no usage adapter\n")
	b.WriteString(menuPaint(colored, "2", "  — = reset time not reported · quotas are provider-specific") + "\n")
	return b.String()
}

func usageCompactBucketValue(bucket *core.QuotaBucket, colored bool, now time.Time, includeReset bool) string {
	if bucket == nil {
		return menuPaint(colored, "2", "—")
	}
	code := usageQuotaColorCode(bucket.RemainingFraction)
	out := menuPaint(colored, code, fmt.Sprintf("%.1f%%", bucket.RemainingFraction*100))
	if includeReset && !bucket.ResetTime.IsZero() {
		out += " " + menuPaint(colored, "2", usageResetLabel(bucket, now))
	}
	return out
}

func usageCompactQuotaSummary(groups []core.QuotaGroup, colored bool, now time.Time) string {
	if len(groups) == 0 {
		return menuPaint(colored, "31", "unavailable")
	}
	includeReset := len(groups) == 1
	parts := make([]string, 0, len(groups))
	for _, group := range groups {
		label := usageGroupLabel(group.Name)
		if label == "Claude / GPT" {
			label = "Claude"
		}
		fiveH := usageCompactBucketValue(usageBucketFor(group, "5h"), colored, now, includeReset)
		weekly := usageCompactBucketValue(usageBucketFor(group, "weekly"), colored, now, includeReset)
		parts = append(parts, label+" "+fiveH+menuPaint(colored, "2", "/")+weekly)
	}
	return strings.Join(parts, menuPaint(colored, "2", " · "))
}

func writeUsageProgressSection(b *strings.Builder, title, colorCode string, targets []core.UsageTarget, results []core.UsageResult, colored bool, now time.Time) {
	if len(targets) == 0 {
		return
	}
	doneCount := 0
	for i := range targets {
		if i < len(results) && results[i].Done {
			doneCount++
		}
	}
	fmt.Fprintf(b, "\n%s  %d/%d\n", menuPaint(colored, colorCode, title), doneCount, len(targets))
	for i, target := range targets {
		name := target.Name
		if target.Active {
			name += " *"
		}
		status := menuPaint(colored, "2", "checking...")
		if i < len(results) && results[i].Done {
			if results[i].Err != nil {
				status = menuPaint(colored, "31", "unavailable")
			} else {
				status = usageCompactQuotaSummary(results[i].Groups, colored, now)
			}
		}
		nameStyled := fmt.Sprintf("%-23s", name)
		if target.Active {
			nameStyled = menuPaint(colored, "1;32", nameStyled)
		}
		fmt.Fprintf(b, "  %s  %s\n", nameStyled, status)
	}
}

func renderUsageProgress(started time.Time, colored bool, agyTargets []core.UsageTarget, agyResults []core.UsageResult, codexTargets []core.UsageTarget, codexResults []core.UsageResult, claudeTargets []core.UsageTarget, claudeResults []core.UsageResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s\n", menuPaint(colored, "1;34", "AIS  USAGE"), menuPaint(colored, "2", started.Format("02 Jan 15:04 MST")))
	writeUsageProgressSection(&b, "ANTIGRAVITY", "1;35", agyTargets, agyResults, colored, started)
	writeUsageProgressSection(&b, "CODEX", "1;36", codexTargets, codexResults, colored, started)
	writeUsageProgressSection(&b, "CLAUDE CODE", "1;33", claudeTargets, claudeResults, colored, started)
	return b.String()
}
