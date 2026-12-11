package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindProjectConfigWalkAndValidation(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "work", "repo", "sub")
	if err := os.MkdirAll(proj, 0700); err != nil {
		t.Fatal(err)
	}
	rcPath := filepath.Join(home, "work", "repo", ProjectConfigFile)
	if err := os.WriteFile(rcPath, []byte("# project pins\ncodex = work\nclaude=max01\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, ok, err := FindProjectConfig(proj, home)
	if err != nil || !ok {
		t.Fatalf("expected .aisrc found, got ok=%v err=%v", ok, err)
	}
	if CanonicalDir(cfg.Path) != CanonicalDir(rcPath) || cfg.Profiles["codex"] != "work" || cfg.Profiles["claude"] != "max01" {
		t.Fatalf("unexpected parsed .aisrc: %#v", cfg)
	}

	// Reject symlinks.
	symDir := filepath.Join(home, "sym")
	if err := os.MkdirAll(symDir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("codex=work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(symDir, ProjectConfigFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := FindProjectConfig(symDir, home); err == nil {
		t.Fatal("accepted symlinked .aisrc")
	}

	// Reject unknown provider or invalid profile name.
	badDir := filepath.Join(home, "bad")
	if err := os.MkdirAll(badDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, ProjectConfigFile), []byte("unknown=work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := FindProjectConfig(badDir, home); err == nil {
		t.Fatal("accepted unknown provider in .aisrc")
	}
}

func TestWriteRemoveProjectPinAndEffectiveSelection(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()
	home := filepath.Dir(s.Root)
	proj := filepath.Join(home, "repo")
	if err := os.MkdirAll(proj, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(st *State) error {
		st.Profiles = append(st.Profiles,
			Profile{Provider: "codex", Name: "global_p", ID: strings.Repeat("a", 32)},
			Profile{Provider: "codex", Name: "proj_p", ID: strings.Repeat("b", 32)},
		)
		st.Active["codex"] = "global_p"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(s, home, []string{"HOME=" + home}, "", nil)

	name, src, err := svc.ResolveEffectiveSelection("codex", proj)
	if err != nil || name != "global_p" || src != "global" {
		t.Fatalf("expected global_p from global, got %q (%q) err=%v", name, src, err)
	}

	if err := WriteProjectPin(proj, "codex", "proj_p"); err != nil {
		t.Fatal(err)
	}
	name, src, err = svc.ResolveEffectiveSelection("codex", proj)
	if err != nil || name != "proj_p" || src != ".aisrc" {
		t.Fatalf("expected proj_p from .aisrc, got %q (%q) err=%v", name, src, err)
	}

	// Missing pinned profile fails closed.
	if err := WriteProjectPin(proj, "codex", "missing_prof"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ResolveEffectiveSelection("codex", proj); err == nil {
		t.Fatal("expected fail-closed error when .aisrc references missing profile")
	}

	if err := RemoveProjectPin(proj, "codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj, ProjectConfigFile)); !os.IsNotExist(err) {
		t.Fatalf("expected empty .aisrc to be removed: %v", err)
	}
}
