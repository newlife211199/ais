package core

import (
	"context"
	"math"
	"sort"
)

// BestAccountResult represents the highest-quota switchable account for a provider.
type BestAccountResult struct {
	Provider string      `json:"provider"`
	Name     string      `json:"name"`
	Kind     AccountKind `json:"kind"`
	Min5h    float64     `json:"min5h"`
	MinWeek  float64     `json:"minWeek"`
}

func summarizeQuotaWindows(groups []QuotaGroup) (min5h, minWeek float64, ok bool) {
	if len(groups) == 0 {
		return 0, 0, false
	}
	has5h := false
	hasWeek := false
	min5h = 1.0
	minWeek = 1.0
	hasAny := false
	for _, g := range groups {
		for _, b := range g.Buckets {
			hasAny = true
			switch b.Window {
			case "5h":
				if !has5h || b.RemainingFraction < min5h {
					min5h = b.RemainingFraction
					has5h = true
				}
			case "weekly":
				if !hasWeek || b.RemainingFraction < minWeek {
					minWeek = b.RemainingFraction
					hasWeek = true
				}
			}
		}
	}
	if !hasAny {
		return 0, 0, false
	}
	return min5h, minWeek, true
}

// SelectBestAccount picks the switchable account (registered or default) with the highest
// remaining 5h quota, breaking ties by weekly quota, active status, registered over default, and name.
func SelectBestAccount(provider string, inv ProviderInventory, quotas map[string][]QuotaGroup) (BestAccountResult, bool) {
	type rankedCandidate struct {
		result BestAccountResult
		active bool
	}
	candidates := make([]rankedCandidate, 0, len(inv.Registered)+1)
	consider := func(entry AccountEntry) {
		key := UsageCacheKey(provider, entry.Kind, entry.Name, entry.DataDir)
		min5h, minWeek, ok := summarizeQuotaWindows(quotas[key])
		if !ok {
			return
		}
		name := entry.Name
		if entry.Kind == AccountDefault {
			name = "default"
		}
		candidates = append(candidates, rankedCandidate{
			result: BestAccountResult{
				Provider: provider,
				Name:     name,
				Kind:     entry.Kind,
				Min5h:    min5h,
				MinWeek:  minWeek,
			},
			active: entry.Active,
		})
	}
	for _, r := range inv.Registered {
		consider(r)
	}
	if inv.Default != nil {
		consider(*inv.Default)
	}
	if len(candidates) == 0 {
		return BestAccountResult{}, false
	}
	const eps = 1e-6
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if math.Abs(a.result.Min5h-b.result.Min5h) > eps {
			return a.result.Min5h > b.result.Min5h
		}
		if math.Abs(a.result.MinWeek-b.result.MinWeek) > eps {
			return a.result.MinWeek > b.result.MinWeek
		}
		if a.active != b.active {
			return a.active
		}
		if a.result.Kind != b.result.Kind {
			return a.result.Kind == AccountRegistered
		}
		return a.result.Name < b.result.Name
	})
	return candidates[0].result, true
}

// ProbeTargetsQuotas runs usage probes for the supplied targets concurrently (excluding unlinked targets)
// and returns a map keyed by UsageCacheKey for targets that succeeded.
func ProbeTargetsQuotas(ctx context.Context, targets []UsageTarget) map[string][]QuotaGroup {
	switchable := make([]UsageTarget, 0, len(targets))
	for _, t := range targets {
		if t.Kind != AccountUnlinked {
			switchable = append(switchable, t)
		}
	}
	out := make(map[string][]QuotaGroup, len(switchable))
	if len(switchable) == 0 {
		return out
	}
	type probeRes struct {
		key    string
		groups []QuotaGroup
		err    error
	}
	sem := make(chan struct{}, MaxUsageConcurrency)
	ch := make(chan probeRes, len(switchable))
	for _, target := range switchable {
		t := target
		key := UsageCacheKey(t.Provider, t.Kind, t.AccountName, t.DataDir)
		go func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				ch <- probeRes{key: key, err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			groups, err := t.Probe()
			ch <- probeRes{key: key, groups: groups, err: err}
		}()
	}
	for range len(switchable) {
		res := <-ch
		if res.err == nil && len(res.groups) > 0 {
			out[res.key] = res.groups
		}
	}
	return out
}
