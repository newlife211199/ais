package main

import (
	"ais/core"
	_ "embed"
	"fmt"
	"math"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed build/tray-template.png
var trayTemplateIcon []byte

//go:embed build/tray-icon.png
var trayColorIcon []byte

// initTrayBeforeRun creates and configures the system tray before app.Run()
// so Wails initializes the native status item, icon, and menu atomically.
func (d *AISDesktopService) initTrayBeforeRun() {
	d.mu.Lock()
	app := d.app
	show := d.settings.ShowInMenuBar
	d.mu.Unlock()
	if app == nil || d.rootCtx.Err() != nil {
		return
	}
	if runtime.GOOS == "linux" && !show {
		return
	}

	d.trayMu.Lock()
	defer d.trayMu.Unlock()
	if d.tray != nil {
		return
	}
	d.createTrayLocked(app)
	d.rebuildTrayMenuLocked(app)
}

func (d *AISDesktopService) onAppStarted() {
	d.trayReady.Store(true)
	d.mu.Lock()
	show := d.settings.ShowInMenuBar
	d.mu.Unlock()
	if !show {
		d.syncTray()
	} else {
		d.refreshTrayMenu()
	}
}

func (d *AISDesktopService) createTrayLocked(app *application.App) {
	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplateIcon)
	} else {
		tray.SetIcon(trayColorIcon)
		tray.OnClick(func() {
			d.ToggleWindowVisibility()
		})
	}
	tray.SetTooltip("AIS Desktop")
	d.tray = tray
}

// syncTray creates, shows, hides, or destroys the system tray / top bar icon
// to match settings.ShowInMenuBar and refreshes its menu items.
func (d *AISDesktopService) syncTray() {
	d.mu.Lock()
	app := d.app
	show := d.settings.ShowInMenuBar
	d.mu.Unlock()
	if app == nil || d.rootCtx.Err() != nil {
		return
	}

	d.trayMu.Lock()
	defer d.trayMu.Unlock()

	if !show {
		if d.tray != nil {
			if runtime.GOOS == "linux" {
				d.tray.Destroy()
				d.tray = nil
				if d.trayMenu != nil {
					d.trayMenu.Destroy()
					d.trayMenu = nil
				}
			} else {
				d.tray.Hide()
			}
		}
		return
	}

	if d.tray == nil {
		d.createTrayLocked(app)
	} else {
		d.tray.Show()
	}

	d.rebuildTrayMenuLocked(app)
}

// refreshTrayMenu updates the top bar / system tray menu when visible.
func (d *AISDesktopService) refreshTrayMenu() {
	if !d.trayReady.Load() {
		return
	}
	d.mu.Lock()
	app := d.app
	show := d.settings.ShowInMenuBar
	d.mu.Unlock()
	if app == nil || !show || d.rootCtx.Err() != nil {
		return
	}

	d.trayMu.Lock()
	defer d.trayMu.Unlock()
	if d.tray == nil {
		return
	}
	d.rebuildTrayMenuLocked(app)
}

func (d *AISDesktopService) rebuildTrayMenuLocked(app *application.App) {
	if app == nil || d.tray == nil {
		return
	}

	d.mu.Lock()
	cfg := d.settings
	mode := d.mode
	visible := d.windowVisible
	refreshing := d.refreshing
	win := d.win
	d.mu.Unlock()

	if win != nil {
		visible = win.IsVisible()
	}

	inv, _ := d.buildInventoryPayload()
	cache, cacheErr := d.svc.Store.ReadUsageCache()
	if cacheErr != nil {
		cache = core.NewUsageCache()
	}
	d.updateTrayLabelLocked(inv, cache, cfg)

	menu := app.NewMenu()

	if visible {
		menu.Add("Hide AIS").OnClick(func(_ *application.Context) {
			d.HideWindow()
		})
	} else {
		menu.Add("Show AIS").OnClick(func(_ *application.Context) {
			d.ShowWindow()
		})
	}

	addedAccounts := false
	for _, g := range inv.Groups {
		if len(g.Registered) == 0 && g.Default == nil {
			continue
		}
		if !addedAccounts {
			menu.AddSeparator()
			addedAccounts = true
		}
		activeName := "none"
		if g.Default != nil && g.Default.Active {
			activeName = "Original CLI"
		}
		for _, r := range g.Registered {
			if r.Active {
				activeName = r.Name
				break
			}
		}

		sub := menu.AddSubmenu(fmt.Sprintf("%s · %s", g.Title, activeName))
		provider := g.Provider
		for _, r := range g.Registered {
			accName := r.Name
			label := accName
			if cfg.ShowEmail && r.Email != "" {
				label = fmt.Sprintf("%s (%s)", accName, r.Email)
			}
			key := core.UsageCacheKey(provider, core.AccountRegistered, accName, "")
			if entry, ok := cache.Entries[key]; ok && entry.Error == "" {
				if minFrac, has := minQuotaFraction(entry.Groups, cfg.SelectedModelGroup[provider]); has {
					label += fmt.Sprintf(" · %d%%", int(math.Round(minFrac*100)))
				}
			}
			sub.AddRadio(label, r.Active).OnClick(func(_ *application.Context) {
				if _, err := d.SwitchAccount(provider, accName); err == nil {
					d.emit(EventStateChanged, map[string]any{"reason": "tray"})
				}
			})
		}
		if g.Default != nil {
			label := "Original CLI"
			if cfg.ShowEmail && g.Default.Email != "" {
				label = fmt.Sprintf("Original CLI (%s)", g.Default.Email)
			}
			key := core.UsageCacheKey(provider, core.AccountDefault, "default", "")
			if entry, ok := cache.Entries[key]; ok && entry.Error == "" {
				if minFrac, has := minQuotaFraction(entry.Groups, cfg.SelectedModelGroup[provider]); has {
					label += fmt.Sprintf(" · %d%%", int(math.Round(minFrac*100)))
				}
			}
			sub.AddRadio(label, g.Default.Active).OnClick(func(_ *application.Context) {
				if _, err := d.SwitchAccount(provider, "default"); err == nil {
					d.emit(EventStateChanged, map[string]any{"reason": "tray"})
				}
			})
		}
		if provider == "agy" || provider == "codex" || provider == "claude" {
			if bestLabel := trayBestSwitchLabel(provider, g, cache); bestLabel != "" {
				sub.AddSeparator()
				sub.Add(bestLabel).OnClick(func(_ *application.Context) {
					if _, err := d.SwitchBestAccount(provider); err == nil {
						d.emit(EventStateChanged, map[string]any{"reason": "tray"})
					}
				})
			}
		}
	}

	menu.AddSeparator()

	refreshLabel := "Refresh Quotas"
	if refreshing {
		refreshLabel = "Refreshing Quotas…"
	}
	refreshItem := menu.Add(refreshLabel)
	refreshItem.SetEnabled(!refreshing)
	refreshItem.OnClick(func(_ *application.Context) {
		_ = d.RefreshAllUsage()
	})

	menu.AddCheckbox("Mini Mode", mode == "mini").OnClick(func(_ *application.Context) {
		nextMode := "mini"
		if mode == "mini" {
			nextMode = "compact"
		}
		_, _ = d.SetWindowMode(nextMode)
	})

	menu.AddCheckbox("Always on Top", cfg.AlwaysOnTop).OnClick(func(_ *application.Context) {
		_, _ = d.ToggleAlwaysOnTop()
	})

	menu.AddSeparator()
	menu.Add("Quit AIS").OnClick(func(_ *application.Context) {
		d.CloseApp()
	})

	oldMenu := d.trayMenu
	d.trayMenu = menu
	d.tray.SetMenu(menu)
	if oldMenu != nil {
		oldMenu.Destroy()
	}
}

func (d *AISDesktopService) updateTrayLabelLocked(inv InventoryPayload, cache core.UsageCache, cfg core.DesktopSettings) {
	if d.tray == nil || runtime.GOOS != "darwin" {
		return
	}
	if !cfg.ShowInMenuBar || !cfg.ShowTrayQuota {
		d.tray.SetLabel("")
		return
	}
	provider := cfg.ActiveProvider
	if provider != "agy" && provider != "codex" && provider != "claude" {
		provider = "agy"
		if len(inv.Active) > 0 && inv.Active["agy"] == "" {
			switch {
			case inv.Active["codex"] != "":
				provider = "codex"
			case inv.Active["claude"] != "":
				provider = "claude"
			}
		}
	}
	activeName := inv.Active[provider]
	kind := core.AccountRegistered
	cacheName := activeName
	if activeName == "" {
		kind = core.AccountDefault
		cacheName = "default"
	}
	key := core.UsageCacheKey(provider, kind, cacheName, "")
	if entry, ok := cache.Entries[key]; ok && entry.Error == "" {
		if minFrac, has := minQuotaFraction(entry.Groups, cfg.SelectedModelGroup[provider]); has {
			d.tray.SetLabel(fmt.Sprintf(" %d%%", int(math.Round(minFrac*100))))
			return
		}
	}
	d.tray.SetLabel(" —")
}

func trayBestSwitchLabel(provider string, dto ProviderGroupDTO, cache core.UsageCache) string {
	coreGroup := core.ProviderInventory{Provider: provider}
	activeName := "default"
	for _, r := range dto.Registered {
		if r.Active {
			activeName = r.Name
		}
		coreGroup.Registered = append(coreGroup.Registered, core.AccountEntry{
			Provider: provider,
			Name:     r.Name,
			Kind:     core.AccountRegistered,
			Active:   r.Active,
			DataDir:  r.DataDir,
		})
	}
	if dto.Default != nil {
		coreGroup.Default = &core.AccountEntry{
			Provider: provider,
			Name:     "default",
			Kind:     core.AccountDefault,
			Active:   dto.Default.Active,
			DataDir:  dto.Default.DataDir,
		}
	}
	quotas := map[string][]core.QuotaGroup{}
	for k, entry := range cache.Entries {
		if entry.Provider == provider && entry.Error == "" && len(entry.Groups) > 0 {
			quotas[k] = entry.Groups
		}
	}
	best, ok := core.SelectBestAccount(provider, coreGroup, quotas)
	if !ok || best.Name == activeName {
		return ""
	}
	label := best.Name
	if label == "default" {
		label = "Original CLI"
	}
	return fmt.Sprintf("Switch Best (%s · %d%%)", label, int(math.Round(best.Min5h*100)))
}
