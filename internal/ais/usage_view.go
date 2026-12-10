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
	if len([]rune(name)) > 14 {
		return string([]rune(name)[:13]) + "…"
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

func usageCell(bucket *quotaBucket, colored bool, now time.Time, padded bool) string {
	if bucket == nil {
		field := "—"
		if padded {
			field = fmt.Sprintf("%-21s", field)
		}
		return menuPaint(colored, "2", field)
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
	field := fmt.Sprintf("%.1f%% %s", bucket.RemainingFraction*100, reset)
	if padded {
		field = fmt.Sprintf("%-21s", field)
	}
	return menuPaint(colored, code, field)
}

func usageProfileRows(name string, active bool, groups []quotaGroup, colored bool, now time.Time) string {
	var b strings.Builder
	account := name
	if active {
		account += " *"
	}
	if len([]rune(account)) > 12 {
		code := "1"
		if active {
			code = "1;32"
		}
		b.WriteString("  " + menuPaint(colored, code, account) + "\n")
		account = ""
	}
	if len(groups) == 0 {
		accountCode := "1"
		if active {
			accountCode = "1;32"
		}
		fmt.Fprintf(&b, "  %s  %s\n", menuPaint(colored, accountCode, fmt.Sprintf("%-12s", account)), menuPaint(colored, "31", "unavailable  ·  run ais doctor"))
		return b.String()
	}
	for i, group := range groups {
		label := ""
		if i == 0 {
			label = account
		}
		accountCode := "1"
		if active {
			accountCode = "1;32"
		}
		fmt.Fprintf(&b, "  %s  %-14s  %s  %s\n",
			menuPaint(colored, accountCode, fmt.Sprintf("%-12s", label)),
			usageGroupLabel(group.Name),
			usageCell(usageBucketFor(group, "5h"), colored, now, true),
			usageCell(usageBucketFor(group, "weekly"), colored, now, false))
	}
	return b.String()
}
