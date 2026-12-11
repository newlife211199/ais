package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	desktopSettingsFile     = "desktop-settings.json"
	desktopSettingsLockFile = "desktop-settings.lock"
	maxDesktopSettingsBytes = 256 << 10
)

type DesktopSettings struct {
	Version            int               `json:"version"`
	Theme              string            `json:"theme"`
	DefaultMode        string            `json:"defaultMode"`
	AlwaysOnTop        bool              `json:"alwaysOnTop"`
	RememberSize       bool              `json:"rememberSize"`
	RememberPosition   bool              `json:"rememberPosition"`
	CompactWidth       int               `json:"compactWidth"`
	CompactHeight      int               `json:"compactHeight"`
	MiniWidth          int               `json:"miniWidth"`
	MiniHeight         int               `json:"miniHeight"`
	WindowX            int               `json:"windowX"`
	WindowY            int               `json:"windowY"`
	HasPosition        bool              `json:"hasPosition"`
	RefreshPolicy      string            `json:"refreshPolicy"`
	ShowEmail          bool              `json:"showEmail"`
	ShowInMenuBar      bool              `json:"showInMenuBar"`
	RunInBackground    bool              `json:"runInBackground"`
	ShowTrayQuota      bool              `json:"showTrayQuota"`
	QuotaAlerts        bool              `json:"quotaAlerts"`
	LowQuotaThreshold  int               `json:"lowQuotaThreshold"`
	GlobalHotkey       string            `json:"globalHotkey"`
	LaunchAtLogin      bool              `json:"launchAtLogin"`
	ActiveProvider     string            `json:"activeProvider"`
	SelectedModelGroup map[string]string `json:"selectedModelGroup"`
	MiniProviders      []string          `json:"miniProviders"`
	SortBy             string            `json:"sortBy"`
}

func DefaultDesktopSettings() DesktopSettings {
	return DesktopSettings{
		Version:           1,
		Theme:             "dark",
		DefaultMode:       "compact",
		AlwaysOnTop:       false,
		RememberSize:      true,
		RememberPosition:  true,
		CompactWidth:      420,
		CompactHeight:     480,
		MiniWidth:         300,
		MiniHeight:        195,
		RefreshPolicy:     "3m",
		ShowEmail:         true,
		ShowInMenuBar:     true,
		RunInBackground:   true,
		ShowTrayQuota:     true,
		QuotaAlerts:       true,
		LowQuotaThreshold: 20,
		GlobalHotkey:      "CmdOrCtrl+Shift+A",
		LaunchAtLogin:     false,
		ActiveProvider:    "agy",
		SelectedModelGroup: map[string]string{
			"agy": "__all__",
		},
		MiniProviders: []string{"agy", "codex"},
		SortBy:        "name",
	}
}

func ValidateDesktopSettings(s *DesktopSettings) error {
	if s.Version == 0 {
		s.Version = 1
	}
	if s.Version != 1 {
		return errors.New("unsupported desktop settings version")
	}
	switch s.Theme {
	case "system", "dark", "light":
	default:
		return errors.New("invalid theme")
	}
	switch s.DefaultMode {
	case "compact", "mini":
	default:
		return errors.New("invalid default mode")
	}
	switch s.RefreshPolicy {
	case "manual", "on_launch", "3m", "5m", "15m", "30m":
	default:
		return errors.New("invalid refresh policy")
	}
	switch s.SortBy {
	case "", "name", "quota_5h", "quota_week":
		if s.SortBy == "" {
			s.SortBy = "name"
		}
	default:
		return errors.New("invalid sort order")
	}
	if s.CompactWidth < 340 || s.CompactWidth > 1600 {
		s.CompactWidth = 420
	}
	if s.CompactHeight < 360 || s.CompactHeight > 1400 {
		s.CompactHeight = 480
	}
	if s.MiniWidth < 260 || s.MiniWidth > 640 {
		s.MiniWidth = 300
	}
	if s.MiniHeight < 150 || s.MiniHeight > 600 {
		s.MiniHeight = 195
	}
	switch s.LowQuotaThreshold {
	case 5, 10, 20, 30:
	default:
		s.LowQuotaThreshold = 20
	}
	switch s.GlobalHotkey {
	case "", "CmdOrCtrl+Shift+A", "Alt+Space", "CmdOrCtrl+Option+A", "Ctrl+Shift+A":
	default:
		return errors.New("invalid global hotkey")
	}
	switch s.ActiveProvider {
	case "", "agy", "codex", "claude", "opencode", "other":
		if s.ActiveProvider == "" {
			s.ActiveProvider = "agy"
		}
	default:
		s.ActiveProvider = "agy"
	}
	if s.SelectedModelGroup == nil {
		s.SelectedModelGroup = map[string]string{}
	}
	cleanMini := make([]string, 0, len(s.MiniProviders))
	seen := map[string]bool{}
	for _, p := range s.MiniProviders {
		if KnownProvider(p) && !seen[p] {
			seen[p] = true
			cleanMini = append(cleanMini, p)
		}
	}
	if len(cleanMini) == 0 {
		cleanMini = []string{"agy", "codex"}
	}
	s.MiniProviders = cleanMini
	return nil
}

func (s *Store) ReadDesktopSettings() (DesktopSettings, error) {
	path := filepath.Join(s.Root, desktopSettingsFile)
	if err := PrivatePath(path, false); err != nil {
		if os.IsNotExist(err) {
			return DefaultDesktopSettings(), nil
		}
		return DefaultDesktopSettings(), err
	}
	info, err := os.Stat(path)
	if err != nil {
		return DefaultDesktopSettings(), err
	}
	if info.Size() > maxDesktopSettingsBytes {
		return DefaultDesktopSettings(), errors.New("desktop-settings.json exceeds size limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return DefaultDesktopSettings(), err
	}
	defer func() { _ = f.Close() }()
	cfg := DefaultDesktopSettings()
	dec := json.NewDecoder(io.LimitReader(f, maxDesktopSettingsBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return DefaultDesktopSettings(), errors.New("invalid desktop-settings.json")
	}
	if err := ValidateDesktopSettings(&cfg); err != nil {
		return DefaultDesktopSettings(), err
	}
	return cfg, nil
}

func (s *Store) WriteDesktopSettings(ctx context.Context, cfg DesktopSettings) error {
	if err := ValidateDesktopSettings(&cfg); err != nil {
		return err
	}
	ctx, cancel := LockContext(ctx)
	defer cancel()
	release, err := TakeLock(ctx, filepath.Join(s.Root, desktopSettingsLockFile))
	if err != nil {
		return err
	}
	defer release()
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(s.Root, desktopSettingsFile), append(b, '\n'))
}
