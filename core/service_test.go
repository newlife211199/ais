package core

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func testCoreStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "ais"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDesktopSettingsRoundTripAndValidation(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()

	def, err := s.ReadDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if def.Theme != "dark" || def.DefaultMode != "compact" || def.RefreshPolicy != "3m" || !def.ShowEmail || !def.ShowInMenuBar || !def.RunInBackground || def.CompactWidth != 420 || def.CompactHeight != 480 || def.MiniWidth != 300 || def.MiniHeight != 195 {
		t.Fatalf("unexpected default settings: %#v", def)
	}

	def.Theme = "light"
	def.DefaultMode = "mini"
	def.AlwaysOnTop = true
	def.ShowEmail = false
	def.ShowInMenuBar = false
	def.RunInBackground = false
	def.RefreshPolicy = "15m"
	def.WindowX = 120
	def.WindowY = 80
	def.HasPosition = true
	if err := s.WriteDesktopSettings(ctx, def); err != nil {
		t.Fatal(err)
	}

	got, err := s.ReadDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "light" || got.DefaultMode != "mini" || !got.AlwaysOnTop || got.ShowEmail || got.ShowInMenuBar || got.RunInBackground || got.RefreshPolicy != "15m" || !got.HasPosition || got.WindowX != 120 {
		t.Fatalf("roundtrip mismatch: %#v", got)
	}

	// Legacy desktop-settings.json without new fields must default them to true.
	legacy := `{"version":1,"theme":"dark","defaultMode":"compact","refreshPolicy":"3m","showEmail":true}`
	if err := AtomicWrite(filepath.Join(s.Root, desktopSettingsFile), []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	gotLegacy, err := s.ReadDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !gotLegacy.ShowInMenuBar || !gotLegacy.RunInBackground || !gotLegacy.ShowTrayQuota || !gotLegacy.QuotaAlerts || gotLegacy.LowQuotaThreshold != 20 || gotLegacy.GlobalHotkey != "CmdOrCtrl+Shift+A" || gotLegacy.LaunchAtLogin {
		t.Fatalf("legacy settings defaults mismatch: %#v", gotLegacy)
	}

	def.ShowTrayQuota = false
	def.QuotaAlerts = false
	def.LowQuotaThreshold = 10
	def.GlobalHotkey = ""
	def.LaunchAtLogin = true
	if err := s.WriteDesktopSettings(ctx, def); err != nil {
		t.Fatal(err)
	}
	gotNew, err := s.ReadDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if gotNew.ShowTrayQuota || gotNew.QuotaAlerts || gotNew.LowQuotaThreshold != 10 || gotNew.GlobalHotkey != "" || !gotNew.LaunchAtLogin {
		t.Fatalf("new settings roundtrip mismatch: %#v", gotNew)
	}

	bad := def
	bad.GlobalHotkey = "Invalid+Key\n"
	if err := s.WriteDesktopSettings(ctx, bad); err == nil {
		t.Fatal("accepted invalid global hotkey")
	}

	bad = def
	bad.Theme = "neon"
	if err := s.WriteDesktopSettings(ctx, bad); err == nil {
		t.Fatal("accepted invalid theme")
	}

	bad = def
	bad.DefaultMode = "fullscreen"
	if err := s.WriteDesktopSettings(ctx, bad); err == nil {
		t.Fatal("accepted invalid mode")
	}
}

func TestUsageCacheRoundTripConcurrencyAndSecurity(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "prof" + string(rune('a'+i))
			key := UsageCacheKey("agy", AccountRegistered, name, "")
			err := s.UpdateUsageCache(ctx, func(c *UsageCache) error {
				c.UpdatedAt = time.Now().UTC()
				c.Entries[key] = CachedAccountUsage{
					Provider:  "agy",
					Name:      name,
					Kind:      AccountRegistered,
					UpdatedAt: time.Now().UTC(),
					Groups: []QuotaGroup{{
						Name:    "Gemini Models",
						Buckets: []QuotaBucket{{Name: "5h", Window: "5h", RemainingFraction: 0.75}},
					}},
				}
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	cache, err := s.ReadUsageCache()
	if err != nil {
		t.Fatal(err)
	}
	if len(cache.Entries) != 10 {
		t.Fatalf("expected 10 cache entries, got %d", len(cache.Entries))
	}

	if runtime.GOOS != "windows" {
		cachePath := filepath.Join(s.Root, usageCacheFile)
		if err := os.Chmod(cachePath, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ReadUsageCache(); err == nil {
			t.Fatal("accepted world-readable usage-cache.json")
		}
	}
}

func TestServiceLifecycleAndDoctorReport(t *testing.T) {
	s := testCoreStore(t)
	home := t.TempDir()
	bin := t.TempDir()
	codexCLI := filepath.Join(bin, "codex")
	if err := os.WriteFile(codexCLI, []byte("#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'codex-cli 0.172.0'; exit 0; fi\nif [ \"$1\" = login ] && [ \"$2\" = status ]; then echo 'Logged in using ChatGPT'; exit 0; fi\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	svc := NewService(s, home, env, "", func(context.Context, Adapter, string, []string) error {
		return nil
	})
	ctx := context.Background()
	p, err := AdapterFor("codex")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOrLogin(ctx, p, "work", false, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOrLogin(ctx, p, "personal", false, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.CommitSelection(ctx, "codex", "personal"); err != nil {
		t.Fatal(err)
	}
	st, inv, err := svc.Inventory("")
	if err != nil {
		t.Fatal(err)
	}
	if st.Active["codex"] != "personal" || inv.RegisteredCount != 2 {
		t.Fatalf("unexpected inventory/active: %#v %d", st.Active, inv.RegisteredCount)
	}
	if err := svc.Rename(ctx, "codex", "personal", "office"); err != nil {
		t.Fatal(err)
	}
	st, err = s.Read()
	if err != nil || st.Active["codex"] != "office" {
		t.Fatalf("rename did not update active selection: %v %#v", err, st.Active)
	}
	rep, err := BuildDoctorReport(ctx, s, home, env, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.RegisteredCnt != 2 || rep.Problems != 0 {
		t.Fatalf("unexpected doctor report: %#v", rep)
	}
	if err := svc.Remove(ctx, "codex", "office"); err != nil {
		t.Fatal(err)
	}
	st, err = s.Read()
	if err != nil || st.Active["codex"] != "" {
		t.Fatalf("remove did not clear active selection: %v %#v", err, st.Active)
	}
}
