package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutostartPlistAndDesktopEntryLifecycle(t *testing.T) {
	home := t.TempDir()
	appExe := "/Applications/AIS.app/Contents/MacOS/ais-desktop"
	args := resolveAutostartArgs("darwin", appExe)
	if len(args) != 3 || args[0] != "/usr/bin/open" || args[2] != "/Applications/AIS.app" {
		t.Fatalf("unexpected macOS app bundle args: %#v", args)
	}

	if err := syncAutostartAt("darwin", home, appExe, true); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", "dev.ais.desktop.plist")
	b, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(b)
	for _, want := range []string{"dev.ais.desktop", "/usr/bin/open", "/Applications/AIS.app", "<key>RunAtLoad</key>", "<true/>"} {
		if !strings.Contains(content, want) {
			t.Fatalf("plist missing %q:\n%s", want, content)
		}
	}

	if err := syncAutostartAt("darwin", home, appExe, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
		t.Fatalf("plist should be removed when disabled: %v", err)
	}

	if err := syncAutostartAt("linux", home, "/usr/local/bin/ais-desktop", true); err != nil {
		t.Fatal(err)
	}
	deskPath := filepath.Join(home, ".config", "autostart", "ais-desktop.desktop")
	lb, err := os.ReadFile(deskPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lb), `Exec="/usr/local/bin/ais-desktop"`) {
		t.Fatalf("unexpected linux desktop entry:\n%s", string(lb))
	}
	if err := syncAutostartAt("linux", home, "/usr/local/bin/ais-desktop", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(deskPath); !os.IsNotExist(err) {
		t.Fatalf("linux desktop entry not removed: %v", err)
	}
}
