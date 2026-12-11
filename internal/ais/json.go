package ais

import (
	"ais/core"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type listJSON struct {
	Revision        uint64                   `json:"revision"`
	RegisteredCount int                      `json:"registeredCount"`
	Active          map[string]string        `json:"active"`
	Groups          []core.ProviderInventory `json:"groups"`
	InstalledCount  int                      `json:"installedCount"`
}

type usageAccountJSON struct {
	Provider string            `json:"provider"`
	Name     string            `json:"name"`
	Kind     string            `json:"kind"`
	Active   bool              `json:"active"`
	Email    string            `json:"email,omitempty"`
	Groups   []core.QuotaGroup `json:"groups,omitempty"`
	Error    string            `json:"error,omitempty"`
}

type usageJSON struct {
	UpdatedAt            string             `json:"updatedAt"`
	Accounts             []usageAccountJSON `json:"accounts"`
	UnsupportedProviders []string           `json:"unsupportedProviders"`
}

func writeJSON(a *app, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(a.out, string(b))
	return err
}

func (a *app) listJSON() error {
	st, err := a.s.Read()
	if err != nil {
		return err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	return writeJSON(a, listJSON{
		Revision:        st.Revision,
		RegisteredCount: inv.RegisteredCount,
		Active:          st.Active,
		Groups:          inv.Groups,
		InstalledCount:  len(a.installed()),
	})
}

func (a *app) currentCommand(args []string) error {
	var provider string
	asJSON := false
	for _, arg := range args {
		if arg == "--json" {
			asJSON = true
			continue
		}
		if provider == "" && core.KnownProvider(arg) {
			provider = arg
			continue
		}
		return errors.New("usage: ais current [codex|claude|agy|opencode] [--json]")
	}
	cwd := a.workingDir()
	svc := a.svc()
	if provider != "" {
		val, src, err := svc.ResolveEffectiveSelection(provider, cwd)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(a, map[string]string{"provider": provider, "active": val, "source": src})
		}
		_, err = fmt.Fprintln(a.out, val)
		return err
	}
	resolved := make(map[string]string, len(core.MenuProviders))
	sources := make(map[string]string, len(core.MenuProviders))
	for _, p := range core.MenuProviders {
		val, src, err := svc.ResolveEffectiveSelection(p, cwd)
		if err != nil {
			return err
		}
		resolved[p] = val
		sources[p] = src
	}
	if asJSON {
		return writeJSON(a, resolved)
	}
	for _, p := range core.MenuProviders {
		suffix := ""
		if sources[p] == ".aisrc" {
			suffix = " (.aisrc)"
		}
		if _, err := fmt.Fprintf(a.out, "%s: %s%s\n", p, resolved[p], suffix); err != nil {
			return err
		}
	}
	return nil
}

func usageKindLabel(k core.AccountKind) string {
	switch k {
	case core.AccountDefault:
		return "default"
	case core.AccountUnlinked:
		return "unlinked"
	default:
		return "registered"
	}
}

func sanitizeCLIUsageError(err error) string {
	if err == nil {
		return ""
	}
	msg := core.CleanQuotaLabel(err.Error())
	if msg == "" {
		return "unavailable"
	}
	return msg
}

func (a *app) usageJSONReport(ctx context.Context) error {
	st, err := a.s.Read()
	if err != nil {
		return err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	agyTargets := core.AgyUsageTargets(ctx, a.s, a.env, a.selfPath(), inv.Group("agy"))
	codexTargets := core.CodexUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, inv.Group("codex"))
	claudeTargets := core.ClaudeUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, inv.Group("claude"))
	agyResults := make([]core.UsageResult, len(agyTargets))
	codexResults := make([]core.UsageResult, len(codexTargets))
	claudeResults := make([]core.UsageResult, len(claudeTargets))
	total := len(agyTargets) + len(codexTargets) + len(claudeTargets)
	failed := false
	if total > 0 {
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
		for i, t := range agyTargets {
			launch("agy", i, t)
		}
		for i, t := range codexTargets {
			launch("codex", i, t)
		}
		for i, t := range claudeTargets {
			launch("claude", i, t)
		}
		for range total {
			u := <-updates
			if u.Err != nil {
				failed = true
			}
			res := core.UsageResult{Done: true, Groups: u.Groups, Err: u.Err}
			switch {
			case u.Provider == "claude":
				claudeResults[u.Index] = res
			case u.Provider == "codex" || u.IsCodex:
				codexResults[u.Index] = res
			default:
				agyResults[u.Index] = res
			}
		}
	}
	accounts := make([]usageAccountJSON, 0, total)
	appendTargets := func(targets []core.UsageTarget, results []core.UsageResult) {
		for i, t := range targets {
			item := usageAccountJSON{
				Provider: t.Provider,
				Name:     t.AccountName,
				Kind:     usageKindLabel(t.Kind),
				Active:   t.Active,
				Email:    t.Identity,
				Groups:   results[i].Groups,
			}
			if results[i].Err != nil {
				item.Error = sanitizeCLIUsageError(results[i].Err)
			}
			accounts = append(accounts, item)
		}
	}
	appendTargets(agyTargets, agyResults)
	appendTargets(codexTargets, codexResults)
	appendTargets(claudeTargets, claudeResults)
	unsupported := []string{}
	if len(codexTargets) == 0 {
		unsupported = append(unsupported, "codex")
	}
	if len(claudeTargets) == 0 {
		unsupported = append(unsupported, "claude")
	}
	doc := usageJSON{
		UpdatedAt:            time.Now().UTC().Format(time.RFC3339),
		Accounts:             accounts,
		UnsupportedProviders: unsupported,
	}
	if err := writeJSON(a, doc); err != nil {
		return err
	}
	if failed {
		return errors.New("one or more native usage checks failed")
	}
	return nil
}
