package main

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

const (
	EventStateChanged    = "ais:state-changed"
	EventUsageUpdate     = "ais:usage-update"
	EventUsageDone       = "ais:usage-done"
	EventLoginStatus     = "ais:login-status"
	EventWindowMode      = "ais:window-mode"
	EventSettingsChanged = "ais:settings-changed"
)

type AccountDTO struct {
	Provider          string `json:"provider"`
	Name              string `json:"name"`
	DisplayName       string `json:"displayName"`
	Kind              int    `json:"kind"` // 0=registered, 1=default, 2=unlinked
	Active            bool   `json:"active"`
	IsDefaultDir      bool   `json:"isDefaultDir"`
	DataDir           string `json:"dataDir,omitempty"`
	Source            string `json:"source,omitempty"`
	PermissionOK      bool   `json:"permissionOk"`
	Email             string `json:"email,omitempty"`
	DuplicateIdentity bool   `json:"duplicateIdentity"`
	Tag               string `json:"tag,omitempty"`
	Note              string `json:"note,omitempty"`
}

type ProviderGroupDTO struct {
	Provider   string       `json:"provider"`
	Title      string       `json:"title"`
	Supported  bool         `json:"supported"`
	SupportMsg string       `json:"supportMsg,omitempty"`
	Registered []AccountDTO `json:"registered"`
	Default    *AccountDTO  `json:"default,omitempty"`
	Unlinked   []AccountDTO `json:"unlinked"`
}

type InventoryPayload struct {
	Revision        uint64                      `json:"revision"`
	RegisteredCount int                         `json:"registeredCount"`
	Active          map[string]string           `json:"active"`
	Groups          []ProviderGroupDTO          `json:"groups"`
	Installed       []core.DiscoveredAI         `json:"installed"`
	External        []core.ExternalProviderInfo `json:"external"`
}

type UsageEntryDTO struct {
	Key       string            `json:"key"`
	Provider  string            `json:"provider"`
	Name      string            `json:"name"`
	Kind      int               `json:"kind"`
	Groups    []core.QuotaGroup `json:"groups,omitempty"`
	UpdatedAt string            `json:"updatedAt,omitempty"`
	Error     string            `json:"error,omitempty"`
	Updating  bool              `json:"updating"`
}

type UsageUpdateEvent struct {
	Entry UsageEntryDTO `json:"entry"`
}

type UsageDoneEvent struct {
	UpdatedAt string `json:"updatedAt"`
	Failed    int    `json:"failed"`
}

type LoginStatusEvent struct {
	State      string `json:"state"` // "started", "prompt", "success", "error", "cancelled"
	Provider   string `json:"provider"`
	Name       string `json:"name"`
	Message    string `json:"message,omitempty"`
	AuthURL    string `json:"authUrl,omitempty"`
	NeedsInput bool   `json:"needsInput,omitempty"`
}

type BootstrapPayload struct {
	Version    string                   `json:"version"`
	Platform   string                   `json:"platform"`
	Mode       string                   `json:"mode"`
	Inventory  InventoryPayload         `json:"inventory"`
	Usage      map[string]UsageEntryDTO `json:"usage"`
	UsageTime  string                   `json:"usageTime,omitempty"`
	Settings   core.DesktopSettings     `json:"settings"`
	Refreshing bool                     `json:"refreshing"`
}

type AISDesktopService struct {
	svc        *core.Service
	app        *application.App
	win        *application.WebviewWindow
	rootCtx    context.Context
	rootCancel context.CancelFunc

	mu           sync.Mutex
	mode         string
	settings     core.DesktopSettings
	refreshing   bool
	refreshGen   uint64
	usageCancel  context.CancelFunc
	loginActive  bool
	loginCancel  context.CancelFunc
	loginStdin   *os.File
	lastRevision  uint64
	isResizing    bool
	windowVisible bool
	quitting      atomic.Bool
	closeOnce     sync.Once
	onShutdown    func()

	trayMu     sync.Mutex
	tray       *application.SystemTray
	trayMenu   *application.Menu
	trayReady  atomic.Bool
	notifier   *notifications.NotificationService
	alertState map[string]string
}

func NewAISDesktopService(svc *core.Service, settings core.DesktopSettings) *AISDesktopService {
	ctx, cancel := context.WithCancel(context.Background())
	mode := settings.DefaultMode
	if mode != "mini" {
		mode = "compact"
	}
	return &AISDesktopService{
		svc:        svc,
		rootCtx:    ctx,
		rootCancel: cancel,
		mode:       mode,
		settings:   settings,
		alertState: map[string]string{},
	}
}

func (d *AISDesktopService) attachNotifier(n *notifications.NotificationService) {
	d.mu.Lock()
	d.notifier = n
	d.mu.Unlock()
}

func (d *AISDesktopService) attachApp(app *application.App, win *application.WebviewWindow, onShutdown func()) {
	d.mu.Lock()
	d.app = app
	d.win = win
	d.onShutdown = onShutdown
	d.windowVisible = true
	d.mu.Unlock()
}

func (d *AISDesktopService) shutdown() {
	d.closeOnce.Do(func() {
		d.mu.Lock()
		if d.usageCancel != nil {
			d.usageCancel()
		}
		if d.loginCancel != nil {
			d.loginCancel()
		}
		cb := d.onShutdown
		d.mu.Unlock()
		d.rootCancel()
		if cb != nil {
			cb()
		}
	})
}

func (d *AISDesktopService) emit(name string, data any) {
	d.mu.Lock()
	app := d.app
	d.mu.Unlock()
	if app != nil && d.rootCtx.Err() == nil {
		app.Event.Emit(name, data)
	}
}

func (d *AISDesktopService) buildInventoryPayload() (InventoryPayload, error) {
	st, inv, err := d.svc.Inventory("")
	if err != nil {
		return InventoryPayload{}, err
	}
	d.mu.Lock()
	d.lastRevision = st.Revision
	d.mu.Unlock()
	metaStore, metaErr := d.svc.Store.ReadProfileMeta()
	if metaErr != nil {
		metaStore = core.NewProfileMetaStore()
	}

	groups := make([]ProviderGroupDTO, 0, len(inv.Groups))
	for _, g := range inv.Groups {
		emailCounts := map[string]int{}
		for _, r := range g.Registered {
			if r.Email != "" {
				emailCounts[strings.ToLower(r.Email)]++
			}
		}
		if g.Default != nil && g.Default.Email != "" {
			emailCounts[strings.ToLower(g.Default.Email)]++
		}

		dto := ProviderGroupDTO{
			Provider:   g.Provider,
			Title:      core.ProviderTitle(g.Provider),
			Supported:  true,
			Registered: make([]AccountDTO, 0, len(g.Registered)),
			Unlinked:   make([]AccountDTO, 0, len(g.Unlinked)),
		}
		if p, err := core.AdapterFor(g.Provider); err == nil {
			if supErr := p.Supported(); supErr != nil {
				dto.Supported = false
				dto.SupportMsg = supErr.Error()
			}
		}
		for _, r := range g.Registered {
			dup := r.Email != "" && emailCounts[strings.ToLower(r.Email)] > 1
			m := metaStore.Entries[core.ProfileMetaKey(r.Provider, r.Name)]
			dto.Registered = append(dto.Registered, AccountDTO{
				Provider:          r.Provider,
				Name:              r.Name,
				DisplayName:       r.Name,
				Kind:              int(r.Kind),
				Active:            r.Active,
				DataDir:           r.DataDir,
				Email:             r.Email,
				DuplicateIdentity: dup,
				PermissionOK:      true,
				Tag:               m.Tag,
				Note:              m.Note,
			})
		}
		if g.Default != nil {
			dup := g.Default.Email != "" && emailCounts[strings.ToLower(g.Default.Email)] > 1
			m := metaStore.Entries[core.ProfileMetaKey(g.Default.Provider, "default")]
			dto.Default = &AccountDTO{
				Provider:          g.Default.Provider,
				Name:              "default",
				DisplayName:       g.Default.Provider,
				Kind:              int(g.Default.Kind),
				Active:            g.Default.Active,
				IsDefaultDir:      true,
				DataDir:           g.Default.DataDir,
				Email:             g.Default.Email,
				DuplicateIdentity: dup,
				PermissionOK:      true,
				Tag:               m.Tag,
				Note:              m.Note,
			}
		}
		for _, u := range g.Unlinked {
			display := u.Name
			if u.IsDefaultDir {
				display = u.Provider
			}
			dto.Unlinked = append(dto.Unlinked, AccountDTO{
				Provider:     u.Provider,
				Name:         u.Name,
				DisplayName:  display,
				Kind:         int(u.Kind),
				IsDefaultDir: u.IsDefaultDir,
				DataDir:      u.DataDir,
				Source:       u.Source,
				PermissionOK: u.PermissionOK,
				Email:        u.Email,
			})
		}
		if g.Provider == "opencode" && dto.Default == nil {
			if cfgDir, err := core.ResolveExternalOpenTarget(d.svc.Home, d.svc.Env, "opencode", "dir"); err == nil && cfgDir != "" {
				dto.Default = &AccountDTO{
					Provider:     "opencode",
					Name:         "default",
					DisplayName:  "opencode",
					Kind:         int(core.AccountDefault),
					Active:       st.Active["opencode"] == "",
					IsDefaultDir: true,
					DataDir:      cfgDir,
					PermissionOK: true,
				}
			}
		}
		groups = append(groups, dto)
	}

	installed := core.ScanInstalled(d.svc.Home, core.EnvValue(d.svc.Env, "PATH"), d.svc.Self)
	if cursorInfo := core.CollectNamedProviderInfo(d.svc.Home, d.svc.Env, installed, "cursor"); cursorInfo != nil {
		groups = append(groups, ProviderGroupDTO{
			Provider:   "cursor",
			Title:      "CURSOR",
			Supported:  true,
			Registered: []AccountDTO{},
			Default: &AccountDTO{
				Provider:     "cursor",
				Name:         "default",
				DisplayName:  "cursor",
				Kind:         int(core.AccountDefault),
				Active:       true,
				IsDefaultDir: true,
				DataDir:      cursorInfo.ConfigDir,
				Email:        cursorInfo.Account,
				Source:       cursorInfo.ActiveModel,
				PermissionOK: true,
			},
			Unlinked: []AccountDTO{},
		})
	}
	external := core.CollectExternalProviders(d.svc.Home, d.svc.Env, installed)

	return InventoryPayload{
		Revision:        st.Revision,
		RegisteredCount: inv.RegisteredCount,
		Active:          st.Active,
		Groups:          groups,
		Installed:       installed,
		External:        external,
	}, nil
}

func (d *AISDesktopService) GetInstalledAI() []core.DiscoveredAI {
	return core.ScanInstalled(d.svc.Home, core.EnvValue(d.svc.Env, "PATH"), d.svc.Self)
}

func (d *AISDesktopService) GetExternalProviders() []core.ExternalProviderInfo {
	installed := core.ScanInstalled(d.svc.Home, core.EnvValue(d.svc.Env, "PATH"), d.svc.Self)
	return core.CollectExternalProviders(d.svc.Home, d.svc.Env, installed)
}

func (d *AISDesktopService) InspectExternalProvider(id string) (core.ExternalProviderInfo, error) {
	return core.InspectExternalProvider(d.rootCtx, d.svc.Home, d.svc.Env, d.svc.Self, id)
}

func (d *AISDesktopService) GetExternalProviderConfig(id, profile string) (core.ExternalProviderConfig, error) {
	env := d.svc.Env
	if profile != "" && id == "opencode" {
		resolved, err := d.svc.ResolveProfileEnv(id, profile)
		if err != nil {
			return core.ExternalProviderConfig{}, err
		}
		env = resolved
	}
	return core.GetExternalProviderConfig(d.svc.Home, env, id)
}

func (d *AISDesktopService) SaveExternalProviderConfig(profile string, cfg core.ExternalProviderConfig) (core.ExternalProviderInfo, error) {
	env := d.svc.Env
	if profile != "" && cfg.ID == "opencode" {
		resolved, err := d.svc.ResolveProfileEnv(cfg.ID, profile)
		if err != nil {
			return core.ExternalProviderInfo{}, err
		}
		env = resolved
	}
	return core.SaveExternalProviderConfig(d.svc.Home, env, d.svc.Self, cfg)
}

func (d *AISDesktopService) OpenExternalConfig(id, profile, target string) error {
	env := d.svc.Env
	if profile != "" && id == "opencode" {
		resolved, err := d.svc.ResolveProfileEnv(id, profile)
		if err != nil {
			return err
		}
		env = resolved
	}
	path, err := core.ResolveExternalOpenTarget(d.svc.Home, env, id, target)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (d *AISDesktopService) LaunchTerminalAction(target, action, profileName string) error {
	spec, err := resolveTerminalLaunchSpec(d.svc, target, action, profileName)
	if err != nil {
		return err
	}
	return launchCommandInSystemTerminal(spec)
}

func (d *AISDesktopService) InspectOpenCodeProfile(profileName string) ([]string, error) {
	env, err := d.svc.ResolveProfileEnv("opencode", profileName)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 10*time.Second)
	defer cancel()
	return core.InspectOpenCodeEnvAuth(ctx, env, d.svc.Self)
}

func (d *AISDesktopService) GetBootstrap() (BootstrapPayload, error) {
	inv, err := d.buildInventoryPayload()
	if err != nil {
		return BootstrapPayload{}, err
	}
	cache, cacheErr := d.svc.Store.ReadUsageCache()
	if cacheErr != nil {
		cache = core.NewUsageCache()
	}
	usageMap := make(map[string]UsageEntryDTO, len(cache.Entries))
	for k, v := range cache.Entries {
		updated := ""
		if !v.UpdatedAt.IsZero() {
			updated = v.UpdatedAt.Format(time.RFC3339)
		}
		usageMap[k] = UsageEntryDTO{
			Key:       k,
			Provider:  v.Provider,
			Name:      v.Name,
			Kind:      int(v.Kind),
			Groups:    v.Groups,
			UpdatedAt: updated,
			Error:     v.Error,
		}
	}
	usageTime := ""
	if !cache.UpdatedAt.IsZero() {
		usageTime = cache.UpdatedAt.Format(time.RFC3339)
	}
	d.mu.Lock()
	mode := d.mode
	settings := d.settings
	refreshing := d.refreshing
	d.mu.Unlock()

	return BootstrapPayload{
		Version:    core.Version,
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		Mode:       mode,
		Inventory:  inv,
		Usage:      usageMap,
		UsageTime:  usageTime,
		Settings:   settings,
		Refreshing: refreshing,
	}, nil
}

func (d *AISDesktopService) GetState() (InventoryPayload, error) {
	return d.buildInventoryPayload()
}

func (d *AISDesktopService) SwitchAccount(provider, name string) (InventoryPayload, error) {
	if !core.KnownProvider(provider) {
		return InventoryPayload{}, errors.New("unknown provider")
	}
	if name != "default" && !core.ValidName(name) {
		return InventoryPayload{}, errors.New("invalid profile name")
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 10*time.Second)
	defer cancel()
	if err := d.svc.CommitSelection(ctx, provider, name); err != nil {
		return InventoryPayload{}, err
	}
	inv, err := d.buildInventoryPayload()
	if err == nil {
		d.refreshTrayMenu()
	}
	return inv, err
}

func (d *AISDesktopService) RenameAccount(provider, oldName, newName string) (InventoryPayload, error) {
	if !core.KnownProvider(provider) {
		return InventoryPayload{}, errors.New("unknown provider")
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 10*time.Second)
	defer cancel()
	if err := d.svc.Rename(ctx, provider, oldName, newName); err != nil {
		return InventoryPayload{}, err
	}
	// Migrate cached usage entry key if present.
	oldKey := core.UsageCacheKey(provider, core.AccountRegistered, oldName, "")
	newKey := core.UsageCacheKey(provider, core.AccountRegistered, newName, "")
	_ = d.svc.Store.UpdateUsageCache(ctx, func(c *core.UsageCache) error {
		if entry, ok := c.Entries[oldKey]; ok {
			entry.Name = newName
			c.Entries[newKey] = entry
			delete(c.Entries, oldKey)
		}
		return nil
	})
	_ = d.svc.Store.RenameProfileMeta(ctx, provider, oldName, newName)
	inv, err := d.buildInventoryPayload()
	if err == nil {
		d.refreshTrayMenu()
	}
	return inv, err
}

func (d *AISDesktopService) RemoveAccount(provider, name string) (InventoryPayload, error) {
	if !core.KnownProvider(provider) {
		return InventoryPayload{}, errors.New("unknown provider")
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 10*time.Second)
	defer cancel()
	if err := d.svc.Remove(ctx, provider, name); err != nil {
		return InventoryPayload{}, err
	}
	key := core.UsageCacheKey(provider, core.AccountRegistered, name, "")
	_ = d.svc.Store.UpdateUsageCache(ctx, func(c *core.UsageCache) error {
		delete(c.Entries, key)
		return nil
	})
	_ = d.svc.Store.DeleteProfileMeta(ctx, provider, name)
	inv, err := d.buildInventoryPayload()
	if err == nil {
		d.refreshTrayMenu()
	}
	return inv, err
}

func (d *AISDesktopService) SaveAccountMeta(provider, name, tag, note string) (InventoryPayload, error) {
	ctx, cancel := context.WithTimeout(d.rootCtx, 10*time.Second)
	defer cancel()
	if err := d.svc.Store.SetProfileMeta(ctx, provider, name, tag, note); err != nil {
		return InventoryPayload{}, err
	}
	return d.buildInventoryPayload()
}

func (d *AISDesktopService) SwitchBestAccount(provider string) (InventoryPayload, error) {
	if provider != "agy" && provider != "codex" && provider != "claude" {
		return InventoryPayload{}, fmt.Errorf("best-quota selection is not supported for %s", provider)
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 30*time.Second)
	defer cancel()
	st, err := d.svc.Store.Read()
	if err != nil {
		return InventoryPayload{}, err
	}
	inv := core.CollectAccountInventory(d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, provider)
	group := inv.Group(provider)

	quotas := map[string][]core.QuotaGroup{}
	if cache, err := d.svc.Store.ReadUsageCache(); err == nil {
		for k, entry := range cache.Entries {
			if entry.Provider == provider && entry.Error == "" && len(entry.Groups) > 0 {
				quotas[k] = entry.Groups
			}
		}
	}
	best, ok := core.SelectBestAccount(provider, group, quotas)
	if !ok {
		var targets []core.UsageTarget
		switch provider {
		case "agy":
			targets = core.AgyUsageTargets(ctx, d.svc.Store, d.svc.Env, d.svc.Self, group)
		case "codex":
			targets = core.CodexUsageTargets(ctx, d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, group)
		case "claude":
			targets = core.ClaudeUsageTargets(ctx, d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, group)
		}
		quotas = core.ProbeTargetsQuotas(ctx, targets)
		best, ok = core.SelectBestAccount(provider, group, quotas)
		if !ok {
			return InventoryPayload{}, errors.New("no valid quota data available to select best account")
		}
	}
	if err := d.svc.CommitSelection(ctx, provider, best.Name); err != nil {
		return InventoryPayload{}, err
	}
	updated, err := d.buildInventoryPayload()
	if err == nil {
		d.refreshTrayMenu()
	}
	return updated, err
}

func (d *AISDesktopService) GetAccountLaunchEnv(provider, name string) (string, error) {
	if !core.KnownProvider(provider) {
		return "", errors.New("unknown provider")
	}
	if name == "" || name == "default" {
		p, err := core.AdapterFor(provider)
		if err != nil {
			return "", err
		}
		var parts []string
		parts = append(parts, "unset "+p.EnvKey)
		if provider == "agy" {
			parts = append(parts, "unset AGY_CLI_FORCE_FILE_TOKEN_STORAGE AGY_CLI_DISABLE_AUTO_UPDATE")
		}
		if provider == "opencode" {
			parts = append(parts, "unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_CACHE_HOME")
		}
		return strings.Join(parts, "; "), nil
	}
	env, err := d.svc.ResolveProfileEnv(provider, name)
	if err != nil {
		return "", err
	}
	p, err := core.AdapterFor(provider)
	if err != nil {
		return "", err
	}
	var keys []string
	if provider == "opencode" {
		keys = []string{"AIS_OPENCODE_PROFILE_ROOT", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"}
	} else {
		keys = []string{p.EnvKey}
		if provider == "agy" {
			keys = append(keys, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE")
		}
	}
	var exports []string
	for _, k := range keys {
		if v := core.EnvValue(env, k); v != "" {
			exports = append(exports, "export "+k+"="+shellSingleQuote(v))
		}
	}
	if len(exports) == 0 {
		return "", errors.New("profile environment unavailable")
	}
	return strings.Join(exports, "; "), nil
}

func (d *AISDesktopService) LaunchAccountTerminal(provider, name string) error {
	if !core.KnownProvider(provider) && provider != "cursor" {
		return errors.New("unknown provider")
	}
	spec, err := resolveTerminalLaunchSpec(d.svc, provider, "run", name)
	if err != nil {
		return err
	}
	return launchCommandInSystemTerminal(spec)
}

func (d *AISDesktopService) RefreshAllUsage() error {
	d.mu.Lock()
	if d.refreshing {
		d.mu.Unlock()
		return nil
	}
	d.refreshing = true
	d.refreshGen++
	gen := d.refreshGen
	probeCtx, probeCancel := context.WithTimeout(d.rootCtx, 45*time.Second)
	d.usageCancel = probeCancel
	d.mu.Unlock()
	d.refreshTrayMenu()

	go func() {
		defer func() {
			probeCancel()
			d.mu.Lock()
			if d.refreshGen == gen {
				d.refreshing = false
				d.usageCancel = nil
			}
			d.mu.Unlock()
			d.refreshTrayMenu()
		}()

		st, err := d.svc.Store.Read()
		if err != nil {
			d.emit(EventUsageDone, UsageDoneEvent{UpdatedAt: time.Now().UTC().Format(time.RFC3339), Failed: 1})
			return
		}
		prevCache, _ := d.svc.Store.ReadUsageCache()
		inv := core.CollectAccountInventory(d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, "")
		agyTargets := core.AgyUsageTargets(probeCtx, d.svc.Store, d.svc.Env, d.svc.Self, inv.Group("agy"))
		codexTargets := core.CodexUsageTargets(probeCtx, d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, inv.Group("codex"))
		claudeTargets := core.ClaudeUsageTargets(probeCtx, d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, st, inv.Group("claude"))
		targets := append(append(agyTargets, codexTargets...), claudeTargets...)

		total := len(targets)
		if total == 0 {
			now := time.Now().UTC()
			_ = d.svc.Store.UpdateUsageCache(d.rootCtx, func(c *core.UsageCache) error {
				c.UpdatedAt = now
				return nil
			})
			d.emit(EventUsageDone, UsageDoneEvent{UpdatedAt: now.Format(time.RFC3339), Failed: 0})
			return
		}

		sem := make(chan struct{}, core.MaxUsageConcurrency)
		type targetResult struct {
			entry core.CachedAccountUsage
			key   string
		}
		results := make(chan targetResult, total)

		for _, target := range targets {
			t := target
			key := core.UsageCacheKey(t.Provider, t.Kind, t.AccountName, t.DataDir)
			go func() {
				select {
				case sem <- struct{}{}:
				case <-probeCtx.Done():
					results <- targetResult{
						key: key,
						entry: core.CachedAccountUsage{
							Provider:  t.Provider,
							Name:      t.AccountName,
							Kind:      t.Kind,
							UpdatedAt: time.Now().UTC(),
							Error:     "cancelled",
						},
					}
					return
				}
				defer func() { <-sem }()
				groups, probeErr := t.Probe()
				now := time.Now().UTC()
				entry := core.CachedAccountUsage{
					Provider:  t.Provider,
					Name:      t.AccountName,
					Kind:      t.Kind,
					Groups:    groups,
					UpdatedAt: now,
				}
				if probeErr != nil {
					entry.Error = sanitizeUsageError(probeErr)
					entry.Groups = nil
				}
				results <- targetResult{key: key, entry: entry}
			}()
		}

		failed := 0
		collected := make([]targetResult, 0, total)
		for range total {
			res := <-results
			if res.entry.Error != "" {
				if prev, ok := prevCache.Entries[res.key]; ok && len(prev.Groups) > 0 {
					res.entry.Groups = prev.Groups
					if !prev.UpdatedAt.IsZero() {
						res.entry.UpdatedAt = prev.UpdatedAt
					}
				}
			}
			collected = append(collected, res)
			if res.entry.Error != "" {
				failed++
			}
			d.emit(EventUsageUpdate, UsageUpdateEvent{
				Entry: UsageEntryDTO{
					Key:       res.key,
					Provider:  res.entry.Provider,
					Name:      res.entry.Name,
					Kind:      int(res.entry.Kind),
					Groups:    res.entry.Groups,
					UpdatedAt: res.entry.UpdatedAt.Format(time.RFC3339),
					Error:     res.entry.Error,
				},
			})
		}

		now := time.Now().UTC()
		_ = d.svc.Store.UpdateUsageCache(d.rootCtx, func(c *core.UsageCache) error {
			c.UpdatedAt = now
			for _, res := range collected {
				c.Entries[res.key] = res.entry
			}
			return nil
		})
		if latestCache, err := d.svc.Store.ReadUsageCache(); err == nil {
			d.checkQuotaAlerts(st, latestCache)
		}
		d.emit(EventUsageDone, UsageDoneEvent{
			UpdatedAt: now.Format(time.RFC3339),
			Failed:    failed,
		})
	}()

	return nil
}

func (d *AISDesktopService) RefreshAccountUsage(provider, name string, kind int, dataDir string) (UsageEntryDTO, error) {
	if !core.KnownProvider(provider) {
		return UsageEntryDTO{}, errors.New("unknown provider")
	}
	if name != "" && name != "default" && kind == int(core.AccountRegistered) && !core.ValidName(name) {
		return UsageEntryDTO{}, errors.New("invalid profile name")
	}
	k := core.AccountKind(kind)
	if k == core.AccountUnlinked {
		if dataDir == "" || !filepath.IsAbs(dataDir) {
			return UsageEntryDTO{}, errors.New("invalid unlinked directory")
		}
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 25*time.Second)
	defer cancel()
	groups, err := d.svc.ProbeSingleUsage(ctx, provider, name, k, dataDir)
	now := time.Now().UTC()
	key := core.UsageCacheKey(provider, k, name, dataDir)
	cached := core.CachedAccountUsage{
		Provider:  provider,
		Name:      name,
		Kind:      k,
		Groups:    groups,
		UpdatedAt: now,
	}
	if err != nil {
		cached.Error = sanitizeUsageError(err)
		cached.Groups = nil
	}
	_ = d.svc.Store.UpdateUsageCache(d.rootCtx, func(c *core.UsageCache) error {
		c.Entries[key] = cached
		return nil
	})
	if st, stErr := d.svc.Store.Read(); stErr == nil {
		if latestCache, cacheErr := d.svc.Store.ReadUsageCache(); cacheErr == nil {
			d.checkQuotaAlerts(st, latestCache)
		}
	}
	d.refreshTrayMenu()
	dto := UsageEntryDTO{
		Key:       key,
		Provider:  provider,
		Name:      name,
		Kind:      kind,
		Groups:    cached.Groups,
		UpdatedAt: now.Format(time.RFC3339),
		Error:     cached.Error,
	}
	d.emit(EventUsageUpdate, UsageUpdateEvent{Entry: dto})
	return dto, nil
}

func sanitizeUsageError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "not supported") {
		return "unsupported"
	}
	if strings.Contains(msg, "not found") {
		return "native CLI not found"
	}
	if strings.Contains(msg, "overrides isolated account authentication") {
		varName, _, _ := strings.Cut(msg, " ")
		if varName != "" {
			return "env override: " + varName
		}
		return "env override"
	}
	if strings.Contains(msg, "version") {
		return "unsupported CLI version"
	}
	if strings.Contains(msg, "credential") || strings.Contains(msg, "unsafe") {
		return "credential unavailable"
	}
	return "unavailable"
}

var oauthURLPattern = regexp.MustCompile(`https://[^\s"'<>]+`)

type loginStreamScanner struct {
	mu          sync.Mutex
	provider    string
	name        string
	buf         strings.Builder
	authURL     string
	needsInput  bool
	browserOpen bool
	onPrompt    func(authURL string, needsInput, openBrowser bool)
}

func (s *loginStreamScanner) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Bound buffer to 32 KiB; OAuth authorize prompts are small.
	if s.buf.Len() < 32<<10 {
		s.buf.Write(p)
	}
	text := s.buf.String()
	prevURL := s.authURL
	prevInput := s.needsInput
	if s.authURL == "" {
		if m := oauthURLPattern.FindString(text); m != "" {
			s.authURL = strings.TrimRight(m, ".,;)")
		}
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "authorization code") || strings.Contains(lower, "paste code") || strings.Contains(lower, "full url") {
		s.needsInput = true
	}
	if s.authURL != prevURL || s.needsInput != prevInput {
		openNow := false
		if s.provider == "agy" && s.authURL != "" && !s.browserOpen {
			s.browserOpen = true
			openNow = true
		}
		if s.onPrompt != nil {
			s.onPrompt(s.authURL, s.needsInput, openNow)
		}
	}
	return len(p), nil
}

func (d *AISDesktopService) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("only valid https URLs can be opened")
	}
	d.mu.Lock()
	app := d.app
	d.mu.Unlock()
	if app == nil {
		return errors.New("application not ready")
	}
	return app.Browser.OpenURL(u.String())
}

func (d *AISDesktopService) SubmitLoginInput(input string) error {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return errors.New("paste a valid authorization code or callback URL")
	}
	d.mu.Lock()
	stdin := d.loginStdin
	d.mu.Unlock()
	if stdin == nil {
		return errors.New("no active authentication prompt")
	}
	_, err := io.WriteString(stdin, trimmed+"\n")
	return err
}

func (d *AISDesktopService) StartAddOrLogin(provider, name string, relogin bool, fromDir string) error {
	if provider == "cursor" {
		if name != "default" && !relogin {
			return errors.New("Cursor on macOS stores OAuth login in shared macOS Keychain; only the default account is supported")
		}
		if err := d.LaunchTerminalAction("cursor", "login", ""); err != nil {
			return err
		}
		d.emit(EventLoginStatus, LoginStatusEvent{
			State:    "success",
			Provider: "cursor",
			Name:     "default",
			Message:  "Opened Terminal for 'cursor-agent login'. Click Refresh after signing in.",
		})
		return nil
	}
	if !core.KnownProvider(provider) {
		return errors.New("unknown provider")
	}
	if !core.ValidName(name) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	p, err := core.AdapterFor(provider)
	if err != nil {
		return err
	}
	if err := p.Supported(); err != nil {
		return err
	}
	expandedFrom := ""
	if strings.TrimSpace(fromDir) != "" {
		expandedFrom = core.ExpandHomeRef(d.svc.Home, fromDir)
		if !filepath.IsAbs(expandedFrom) {
			return errors.New("--from path must be absolute or start with ~/")
		}
	}

	d.mu.Lock()
	if d.loginActive {
		d.mu.Unlock()
		return errors.New("another authentication flow is already in progress")
	}
	stdinR, stdinW, pipeErr := os.Pipe()
	if pipeErr != nil {
		d.mu.Unlock()
		return pipeErr
	}
	ctx, cancel := context.WithTimeout(d.rootCtx, 5*time.Minute)
	d.loginActive = true
	d.loginCancel = cancel
	d.loginStdin = stdinW
	d.mu.Unlock()

	d.emit(EventLoginStatus, LoginStatusEvent{
		State:    "started",
		Provider: provider,
		Name:     name,
		Message:  fmt.Sprintf("Starting official %s authentication for %s…", provider, name),
	})

	go func() {
		defer func() {
			_ = stdinR.Close()
			_ = stdinW.Close()
			cancel()
			d.mu.Lock()
			d.loginActive = false
			d.loginCancel = nil
			d.loginStdin = nil
			d.mu.Unlock()
		}()

		scanner := &loginStreamScanner{
			provider: provider,
			name:     name,
			onPrompt: func(authURL string, needsInput, openBrowser bool) {
				if openBrowser {
					_ = d.OpenExternalURL(authURL)
				}
				msg := "Complete sign-in in your browser."
				if needsInput {
					msg = "Sign in via browser, then paste the authorization code or callback URL below."
				}
				d.emit(EventLoginStatus, LoginStatusEvent{
					State:      "prompt",
					Provider:   provider,
					Name:       name,
					Message:    msg,
					AuthURL:    authURL,
					NeedsInput: needsInput,
				})
			},
		}

		desktopSvc := core.NewService(d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, func(c context.Context, ad core.Adapter, root string, env []string) error {
			native, err := core.FindNative(ad.ID, core.EnvValue(env, "PATH"), d.svc.Self)
			if err != nil {
				return err
			}
			if ad.ID == "opencode" {
				return d.authenticateOpenCodeInTerminal(c, ad, native, name, env)
			}
			return ad.Authenticate(c, native, env, stdinR, scanner, scanner)
		})

		err := desktopSvc.AddOrLogin(ctx, p, name, relogin, expandedFrom, nil)
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				d.emit(EventLoginStatus, LoginStatusEvent{
					State:    "cancelled",
					Provider: provider,
					Name:     name,
					Message:  "Authentication cancelled; previous state unchanged.",
				})
				return
			}
			d.emit(EventLoginStatus, LoginStatusEvent{
				State:    "error",
				Provider: provider,
				Name:     name,
				Message:  err.Error(),
			})
			return
		}
		d.emit(EventLoginStatus, LoginStatusEvent{
			State:    "success",
			Provider: provider,
			Name:     name,
			Message:  fmt.Sprintf("Saved %s / %s.", provider, name),
		})
		d.emit(EventStateChanged, map[string]any{"reason": "login"})
		d.refreshTrayMenu()
	}()

	return nil
}

func (d *AISDesktopService) authenticateOpenCodeInTerminal(ctx context.Context, ad core.Adapter, native, name string, env []string) error {
	if err := ad.Supported(); err != nil {
		return err
	}
	if err := ad.CheckVersion(ctx, native); err != nil {
		return err
	}
	spec, err := resolveOpenCodeLaunchSpec(env, d.svc.Self, "auth-login", name)
	if err != nil {
		return err
	}
	if err := launchCommandInSystemTerminal(spec); err != nil {
		return err
	}
	d.emit(EventLoginStatus, LoginStatusEvent{
		State:    "prompt",
		Provider: "opencode",
		Name:     name,
		Message:  "Opened Terminal for 'opencode auth login'. Complete login there; AIS will detect and save this profile automatically.",
	})
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if ad.LoggedIn(ctx, native, env) {
				return nil
			}
		}
	}
}

func (d *AISDesktopService) CancelLogin() error {
	d.mu.Lock()
	cancel := d.loginCancel
	stdin := d.loginStdin
	d.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if cancel != nil {
		cancel()
	}
	return nil
}

func (d *AISDesktopService) RunDoctor(checkAuth bool) (core.DoctorReport, error) {
	ctx, cancel := context.WithTimeout(d.rootCtx, 30*time.Second)
	defer cancel()
	return core.BuildDoctorReport(ctx, d.svc.Store, d.svc.Home, d.svc.Env, d.svc.Self, checkAuth)
}

func (d *AISDesktopService) GetRetainedRoots() (core.GCReport, error) {
	return d.svc.ListRetainedRoots()
}

func (d *AISDesktopService) CleanRetainedRoots(logout bool) (core.GCReport, error) {
	ctx, cancel := context.WithTimeout(d.rootCtx, 30*time.Second)
	defer cancel()
	return d.svc.PruneRetainedRoots(ctx, core.GCOptions{
		DryRun: false,
		Logout: logout,
	})
}

func (d *AISDesktopService) SaveSettings(cfg core.DesktopSettings) (core.DesktopSettings, error) {
	d.mu.Lock()
	// Preserve current window bounds if caller didn't alter them.
	if cfg.CompactWidth == 0 {
		cfg.CompactWidth = d.settings.CompactWidth
	}
	if cfg.CompactHeight == 0 {
		cfg.CompactHeight = d.settings.CompactHeight
	}
	if cfg.MiniWidth == 0 {
		cfg.MiniWidth = d.settings.MiniWidth
	}
	if cfg.MiniHeight == 0 {
		cfg.MiniHeight = d.settings.MiniHeight
	}
	cfg.HasPosition = d.settings.HasPosition
	cfg.WindowX = d.settings.WindowX
	cfg.WindowY = d.settings.WindowY
	prevCfg := d.settings
	win := d.win
	app := d.app
	d.mu.Unlock()

	if err := core.ValidateDesktopSettings(&cfg); err != nil {
		return core.DesktopSettings{}, err
	}
	if cfg.LaunchAtLogin != prevCfg.LaunchAtLogin {
		if err := syncAutostart(d.svc.Home, cfg.LaunchAtLogin); err != nil {
			return core.DesktopSettings{}, err
		}
	}
	if cfg.GlobalHotkey != prevCfg.GlobalHotkey && app != nil {
		if err := d.syncGlobalHotkey(app, prevCfg.GlobalHotkey, cfg.GlobalHotkey); err != nil {
			return core.DesktopSettings{}, err
		}
	}
	if err := d.svc.Store.WriteDesktopSettings(d.rootCtx, cfg); err != nil {
		return core.DesktopSettings{}, err
	}
	d.mu.Lock()
	d.settings = cfg
	d.mu.Unlock()

	if win != nil {
		win.SetAlwaysOnTop(cfg.AlwaysOnTop)
		applyWindowThemeColor(win, cfg.Theme)
	}
	d.syncTray()
	return cfg, nil
}

func (d *AISDesktopService) syncGlobalHotkey(app *application.App, prev, next string) error {
	if app == nil || app.GlobalShortcut == nil {
		return nil
	}
	if prev != "" && app.GlobalShortcut.IsRegistered(prev) {
		_ = app.GlobalShortcut.Unregister(prev)
	}
	if next == "" {
		return nil
	}
	if err := app.GlobalShortcut.Register(next, func() {
		d.ToggleWindowVisibility()
	}); err != nil {
		if prev != "" {
			_ = app.GlobalShortcut.Register(prev, func() {
				d.ToggleWindowVisibility()
			})
		}
		return fmt.Errorf("could not register global shortcut %s: %w", next, err)
	}
	return nil
}

func (d *AISDesktopService) SetWindowMode(mode string) (core.DesktopSettings, error) {
	if mode != "compact" && mode != "mini" {
		return core.DesktopSettings{}, errors.New("invalid window mode")
	}
	d.mu.Lock()
	win := d.win
	app := d.app
	prevMode := d.mode
	cfg := d.settings
	if win != nil && cfg.RememberSize && prevMode != mode {
		w, h := win.Size()
		if w > 0 && h > 0 {
			if prevMode == "mini" {
				cfg.MiniWidth = clampInt(w, 260, 640)
				cfg.MiniHeight = clampInt(h, 150, 600)
			} else {
				cfg.CompactWidth = clampInt(w, 340, 1600)
				cfg.CompactHeight = clampInt(h, 360, 1400)
			}
		}
	}
	d.mode = mode
	d.settings = cfg
	d.isResizing = true
	d.mu.Unlock()

	if win != nil {
		if mode == "mini" {
			win.SetMinSize(260, 150)
			win.SetSize(cfg.MiniWidth, cfg.MiniHeight)
		} else {
			win.SetMinSize(340, 360)
			win.SetSize(cfg.CompactWidth, cfg.CompactHeight)
		}
		if app != nil {
			clampWindowToVisibleScreen(win, app)
		}
	}
	d.mu.Lock()
	d.isResizing = false
	d.mu.Unlock()

	_ = d.svc.Store.WriteDesktopSettings(d.rootCtx, cfg)
	d.emit(EventWindowMode, mode)
	d.refreshTrayMenu()
	return cfg, nil
}

func (d *AISDesktopService) ToggleAlwaysOnTop() (bool, error) {
	d.mu.Lock()
	cfg := d.settings
	cfg.AlwaysOnTop = !cfg.AlwaysOnTop
	win := d.win
	d.settings = cfg
	d.mu.Unlock()

	if win != nil {
		win.SetAlwaysOnTop(cfg.AlwaysOnTop)
	}
	if err := d.svc.Store.WriteDesktopSettings(d.rootCtx, cfg); err != nil {
		return cfg.AlwaysOnTop, err
	}
	d.emit(EventSettingsChanged, cfg)
	d.refreshTrayMenu()
	return cfg.AlwaysOnTop, nil
}

func (d *AISDesktopService) setWindowVisible(visible bool) {
	d.mu.Lock()
	d.windowVisible = visible
	d.mu.Unlock()
}

func (d *AISDesktopService) isQuitting() bool {
	return d.quitting.Load()
}

func (d *AISDesktopService) markQuitting() {
	d.quitting.Store(true)
}

func (d *AISDesktopService) shouldHideOnClose() bool {
	d.mu.Lock()
	cfg := d.settings
	d.mu.Unlock()
	if !cfg.RunInBackground {
		return false
	}
	if runtime.GOOS != "darwin" && !cfg.ShowInMenuBar {
		return false
	}
	return true
}

func (d *AISDesktopService) ShowWindow() {
	d.mu.Lock()
	win := d.win
	app := d.app
	d.windowVisible = true
	d.mu.Unlock()
	if win != nil {
		if win.IsMinimised() {
			win.UnMinimise()
		}
		win.Show()
		if app != nil {
			clampWindowToVisibleScreen(win, app)
		}
		win.Focus()
	}
	d.checkExternalStateChange()
	d.refreshTrayMenu()
}

func (d *AISDesktopService) HideWindow() {
	d.captureWindowBounds()
	d.mu.Lock()
	win := d.win
	d.windowVisible = false
	d.mu.Unlock()
	if win != nil {
		win.Hide()
	}
	d.refreshTrayMenu()
}

func (d *AISDesktopService) ToggleWindowVisibility() {
	d.mu.Lock()
	win := d.win
	visible := d.windowVisible
	d.mu.Unlock()
	if win != nil {
		visible = win.IsVisible()
	}
	if visible {
		d.HideWindow()
		return
	}
	d.ShowWindow()
}

func (d *AISDesktopService) CloseWindow() {
	if d.shouldHideOnClose() {
		d.HideWindow()
		return
	}
	d.CloseApp()
}

func (d *AISDesktopService) MinimizeWindow() {
	d.mu.Lock()
	win := d.win
	d.mu.Unlock()
	if win != nil {
		win.Minimise()
	}
}

func (d *AISDesktopService) CloseApp() {
	d.quitting.Store(true)
	d.mu.Lock()
	win := d.win
	app := d.app
	d.mu.Unlock()
	d.captureWindowBounds()
	d.shutdown()
	if win != nil {
		win.Close()
	}
	if app != nil {
		app.Quit()
	}
}

func (d *AISDesktopService) captureWindowBounds() {
	d.mu.Lock()
	win := d.win
	mode := d.mode
	cfg := d.settings
	resizing := d.isResizing
	visible := d.windowVisible
	d.mu.Unlock()
	if win == nil || resizing || !visible || win.IsMinimised() {
		return
	}
	if cfg.RememberSize {
		w, h := win.Size()
		if w > 0 && h > 0 {
			if mode == "mini" {
				cfg.MiniWidth = clampInt(w, 260, 640)
				cfg.MiniHeight = clampInt(h, 150, 600)
			} else {
				cfg.CompactWidth = clampInt(w, 340, 1600)
				cfg.CompactHeight = clampInt(h, 360, 1400)
			}
		}
	}
	if cfg.RememberPosition {
		x, y := win.Position()
		cfg.WindowX = x
		cfg.WindowY = y
		cfg.HasPosition = true
	}
	d.mu.Lock()
	d.settings = cfg
	d.mu.Unlock()
	_ = d.svc.Store.WriteDesktopSettings(d.rootCtx, cfg)
}

func (d *AISDesktopService) checkExternalStateChange() {
	st, err := d.svc.Store.Read()
	if err != nil {
		return
	}
	d.mu.Lock()
	changed := st.Revision != d.lastRevision
	d.mu.Unlock()
	if changed {
		d.emit(EventStateChanged, map[string]any{"reason": "external"})
		d.refreshTrayMenu()
	}
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func isWindowVisibleOnAnyScreen(x, y, w, h int, screens []*application.Screen) bool {
	if len(screens) == 0 {
		return false
	}
	winRect := application.Rect{X: x, Y: y, Width: w, Height: h}
	for _, scr := range screens {
		if scr == nil {
			continue
		}
		inter := scr.WorkArea.Intersect(winRect)
		if !inter.IsEmpty() && inter.Width >= 80 && inter.Height >= 60 {
			return true
		}
	}
	return false
}

func clampWindowToVisibleScreen(win *application.WebviewWindow, app *application.App) {
	screens := app.Screen.GetAll()
	if len(screens) == 0 {
		return
	}
	x, y := win.Position()
	w, h := win.Size()
	if w <= 0 || h <= 0 {
		return
	}
	target := app.Screen.ScreenNearestDipRect(application.Rect{X: x, Y: y, Width: w, Height: h})
	if target == nil {
		target = app.Screen.GetPrimary()
	}
	if target == nil {
		target = screens[0]
	}
	area := target.WorkArea
	nx := x
	ny := y
	if nx+w > area.X+area.Width {
		nx = area.X + area.Width - w
	}
	if ny+h > area.Y+area.Height {
		ny = area.Y + area.Height - h
	}
	if nx < area.X {
		nx = area.X
	}
	if ny < area.Y {
		ny = area.Y
	}
	if nx != x || ny != y {
		win.SetPosition(nx, ny)
	}
}

func applyWindowThemeColor(win *application.WebviewWindow, theme string) {
	if win == nil {
		return
	}
	if theme == "light" {
		win.SetBackgroundColour(application.NewRGB(247, 248, 250))
		return
	}
	win.SetBackgroundColour(application.NewRGB(25, 27, 32))
}

func (d *AISDesktopService) applyWindowTheme(win *application.WebviewWindow, theme string) {
	applyWindowThemeColor(win, theme)
}
