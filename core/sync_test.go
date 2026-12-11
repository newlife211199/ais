package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncProfileAssetsDryRunForceOnlyAndExclusions(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()
	home := filepath.Dir(s.Root)

	// Setup default ~/.codex source with config.toml, skills, and secret auth.json.
	defaultCodex := filepath.Join(home, ".codex")
	if err := PrivateDir(filepath.Join(defaultCodex, "skills", "lint")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultCodex, "config.toml"), []byte("model = \"gpt-5\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultCodex, "skills", "lint", "SKILL.md"), []byte("skill-v2"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultCodex, "auth.json"), []byte("SECRET-DEFAULT-TOKEN"), 0600); err != nil {
		t.Fatal(err)
	}

	// Setup two profiles: managed target and linked external target.
	managedID := strings.Repeat("a", 32)
	linkedID := strings.Repeat("b", 32)
	if err := s.Update(ctx, func(st *State) error {
		st.Profiles = append(st.Profiles,
			Profile{Provider: "codex", Name: "work", ID: managedID},
			Profile{Provider: "codex", Name: "ext", ID: linkedID},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	profilesBase := filepath.Join(s.Root, "profiles")
	if err := PrivateDir(profilesBase); err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Join(profilesBase, managedID)
	if err := PrivateDir(workDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "config.toml"), []byte("model = \"custom\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "auth.json"), []byte("WORK-SECRET"), 0600); err != nil {
		t.Fatal(err)
	}

	extSource := filepath.Join(t.TempDir(), "ext-codex")
	if err := PrivateDir(extSource); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extSource, "auth.json"), []byte("EXT-SECRET"), 0600); err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(profilesBase, linkedID)
	if err := PrivateDir(linkedDir); err != nil {
		t.Fatal(err)
	}
	if err := WriteCodexLink(linkedDir, extSource, s.Root); err != nil {
		t.Fatal(err)
	}

	svc := NewService(s, home, []string{"HOME=" + home}, "", nil)

	// Dry run copies nothing.
	dry, err := svc.SyncProfileAssets(ctx, SyncOptions{
		Provider: "codex",
		From:     "default",
		All:      true,
		DryRun:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dry.Results) != 2 {
		t.Fatalf("expected 2 results (work + ext skipped), got %#v", dry.Results)
	}
	if _, err := os.Stat(filepath.Join(workDir, "skills", "lint", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote skill file")
	}

	// Non-force sync copies skills, skips existing config.toml, preserves auth.json, skips linked target.
	rep, err := svc.SyncProfileAssets(ctx, SyncOptions{
		Provider: "codex",
		From:     "default",
		All:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	byTarget := map[string]SyncTargetReport{}
	for _, r := range rep.Results {
		byTarget[r.Target] = r
	}
	if len(byTarget["work"].Copied) != 1 || len(byTarget["work"].Skipped) != 1 {
		t.Fatalf("unexpected sync result for work: %#v", byTarget["work"])
	}
	if byTarget["ext"].Error == "" {
		t.Fatalf("expected linked target to be skipped with error note, got %#v", byTarget["ext"])
	}
	bCfg, _ := os.ReadFile(filepath.Join(workDir, "config.toml"))
	if string(bCfg) != "model = \"custom\"\n" {
		t.Fatalf("non-force overwrote config.toml: %q", string(bCfg))
	}
	bAuth, _ := os.ReadFile(filepath.Join(workDir, "auth.json"))
	if string(bAuth) != "WORK-SECRET" {
		t.Fatalf("sync modified work auth.json: %q", string(bAuth))
	}

	// Force + --only config.toml overwrites config.toml cleanly.
	repForce, err := svc.SyncProfileAssets(ctx, SyncOptions{
		Provider: "codex",
		From:     "default",
		Targets:  []string{"work"},
		Only:     []string{"config.toml"},
		Force:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(repForce.Results[0].Overwritten) != 1 {
		t.Fatalf("expected config.toml overwritten: %#v", repForce.Results[0])
	}
	bCfg, _ = os.ReadFile(filepath.Join(workDir, "config.toml"))
	if string(bCfg) != "model = \"gpt-5\"\n" {
		t.Fatalf("force did not overwrite config.toml: %q", string(bCfg))
	}
}

func TestSyncClaudePrefsAndOpenCodeXDG(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()
	home := filepath.Dir(s.Root)

	// Claude global prefs in ~/.claude.json
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"secret@example.com"},"theme":"dark","primaryApiKey":"SECRET"}`), 0600); err != nil {
		t.Fatal(err)
	}
	claudeID := strings.Repeat("c", 32)
	ocID := strings.Repeat("d", 32)
	if err := s.Update(ctx, func(st *State) error {
		st.Profiles = append(st.Profiles,
			Profile{Provider: "claude", Name: "max01", ID: claudeID},
			Profile{Provider: "opencode", Name: "oc1", ID: ocID},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	profilesBase := filepath.Join(s.Root, "profiles")
	if err := PrivateDir(profilesBase); err != nil {
		t.Fatal(err)
	}
	claudeDir := filepath.Join(profilesBase, claudeID)
	if err := PrivateDir(claudeDir); err != nil {
		t.Fatal(err)
	}
	ocDir := filepath.Join(profilesBase, ocID)
	if err := PrivateDir(filepath.Join(ocDir, "xdg", "config", "opencode")); err != nil {
		t.Fatal(err)
	}
	defaultOC := filepath.Join(home, ".config", "opencode")
	if err := PrivateDir(defaultOC); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultOC, "opencode.json"), []byte(`{"model":"gpt-5"}`), 0600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(s, home, []string{"HOME=" + home}, "", nil)

	if _, err := svc.SyncProfileAssets(ctx, SyncOptions{Provider: "claude", From: "default", Targets: []string{"max01"}}); err != nil {
		t.Fatal(err)
	}
	prefs, err := os.ReadFile(filepath.Join(claudeDir, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prefs), "SECRET") || strings.Contains(string(prefs), "oauthAccount") || !strings.Contains(string(prefs), "dark") {
		t.Fatalf("unexpected synced .claude.json: %s", string(prefs))
	}

	if _, err := svc.SyncProfileAssets(ctx, SyncOptions{Provider: "opencode", From: "default", Targets: []string{"oc1"}}); err != nil {
		t.Fatal(err)
	}
	ocCfg, err := os.ReadFile(filepath.Join(ocDir, "xdg", "config", "opencode", "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ocCfg), "gpt-5") {
		t.Fatalf("unexpected synced opencode.json: %s", string(ocCfg))
	}
}
