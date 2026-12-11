package main

import (
	"ais/core"
	"fmt"
	"math"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func minQuotaFraction(groups []core.QuotaGroup, preferredGroup string) (float64, bool) {
	if len(groups) == 0 {
		return 0, false
	}
	filtered := groups
	if preferredGroup != "" && preferredGroup != "__all__" {
		for _, g := range groups {
			if g.Name == preferredGroup {
				filtered = []core.QuotaGroup{g}
				break
			}
		}
	}
	minFrac := 1.0
	found := false
	for _, g := range filtered {
		for _, b := range g.Buckets {
			if !found || b.RemainingFraction < minFrac {
				minFrac = b.RemainingFraction
				found = true
			}
		}
	}
	return minFrac, found
}

func evaluateQuotaAlert(prevState, provider, name string, threshold int, minFrac float64) (nextState, title, body string, shouldNotify bool) {
	if threshold <= 0 {
		threshold = 20
	}
	pct := int(math.Round(minFrac * 100))
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	label := name
	if label == "" || label == "default" {
		label = "Original CLI"
	}
	provTitle := core.ProviderTitle(provider)

	if pct == 0 {
		if prevState != "depleted" {
			return "depleted", fmt.Sprintf("%s Quota Depleted", provTitle), fmt.Sprintf("%s (%s) quota depleted (0%%).", provTitle, label), true
		}
		return "depleted", "", "", false
	}
	if pct <= threshold {
		if prevState == "" || prevState == "normal" {
			return "low", fmt.Sprintf("%s Quota Low", provTitle), fmt.Sprintf("%s (%s) quota low (%d%% remaining).", provTitle, label, pct), true
		}
		return prevState, "", "", false
	}
	if pct >= 90 && (prevState == "low" || prevState == "depleted") {
		return "normal", fmt.Sprintf("%s Quota Reset", provTitle), fmt.Sprintf("%s (%s) quota reset (%d%%).", provTitle, label, pct), true
	}
	return "normal", "", "", false
}

func (d *AISDesktopService) checkQuotaAlerts(st core.State, cache core.UsageCache) {
	d.mu.Lock()
	cfg := d.settings
	notifier := d.notifier
	if d.alertState == nil {
		d.alertState = map[string]string{}
	}
	d.mu.Unlock()

	if !cfg.QuotaAlerts || notifier == nil {
		return
	}

	type pendingNotice struct {
		id    string
		title string
		body  string
	}
	var notices []pendingNotice

	for _, provider := range []string{"agy", "codex", "claude"} {
		activeName := st.Active[provider]
		kind := core.AccountRegistered
		cacheName := activeName
		if activeName == "" {
			kind = core.AccountDefault
			cacheName = "default"
		}
		key := core.UsageCacheKey(provider, kind, cacheName, "")
		entry, ok := cache.Entries[key]
		if !ok || entry.Error != "" || len(entry.Groups) == 0 {
			continue
		}
		minFrac, hasBuckets := minQuotaFraction(entry.Groups, cfg.SelectedModelGroup[provider])
		if !hasBuckets {
			continue
		}
		alertKey := provider + ":" + cacheName
		d.mu.Lock()
		prev := d.alertState[alertKey]
		next, title, body, notify := evaluateQuotaAlert(prev, provider, cacheName, cfg.LowQuotaThreshold, minFrac)
		d.alertState[alertKey] = next
		d.mu.Unlock()
		if notify {
			notices = append(notices, pendingNotice{
				id:    "ais-quota-" + provider + "-" + cacheName,
				title: title,
				body:  body,
			})
		}
	}

	for _, n := range notices {
		_ = notifier.SendNotification(notifications.NotificationOptions{
			ID:       n.id,
			Title:    n.title,
			Body:     n.body,
			ThreadID: "ais-quota-alerts",
		})
	}
}
