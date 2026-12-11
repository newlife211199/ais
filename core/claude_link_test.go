package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeLinkValidationAddVerifyEnvAndProtection(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()
	home := filepath.Dir(s.Root)

	// External Claude dir with .claude.json oauthAccount (Keychain-backed style) or .credentials.json.
	extDir := filepath.Join(home, ".claude-work")
	if err := PrivateDir(extDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"work@claude.ai"}}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Reject path inside AIS profiles.
	if _, err := ValidateExternalClaudeDir(filepath.Join(s.Root, "profiles", "abc"), s.Root); err == nil {
		t.Fatal("accepted path inside AIS profiles")
	}

	// Reject empty directory without credentials or oauthAccount.
	emptyDir := filepath.Join(home, ".claude-empty")
	if err := PrivateDir(emptyDir); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateExternalClaudeDir(emptyDir, s.Root); err == nil {
		t.Fatal("accepted empty claude directory")
	}

	// Fake claude CLI checking CLAUDE_CONFIG_DIR == extDir.
	bin := t.TempDir()
	claudeScript := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '2.1.334 (Claude Code)'; exit 0; fi\nif [ \"$1\" = auth ] && [ \"$2\" = status ]; then\n  if [ \"$CLAUDE_CONFIG_DIR\" = \"" + CanonicalDir(extDir) + "\" ]; then\n    echo '{\"loggedIn\":true,\"authMethod\":\"claude.ai\",\"apiProvider\":\"firstParty\"}'\n    exit 0\n  fi\n  exit 1\nfi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(claudeScript), 0700); err != nil {
		t.Fatal(err)
	}

	svc := NewService(s, home, []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}, "", nil)
	p, _ := AdapterFor("claude")
	if err := svc.AddOrLogin(ctx, p, "work", false, extDir, nil); err != nil {
		t.Fatal(err)
	}

	st, inv, err := svc.Inventory("claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Group("claude").Registered) != 1 || inv.Group("claude").Registered[0].Email != "work@claude.ai" {
		t.Fatalf("unexpected claude inventory: %#v", inv.Group("claude"))
	}
	prof, _ := st.Find("claude", "work")
	root, _ := s.ProfileRoot(prof)
	if _, err := os.Stat(filepath.Join(root, ".credentials.json")); !os.IsNotExist(err) {
		t.Fatal("linked claude profile should not copy credentials")
	}

	env, err := svc.ResolveProfileEnv("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	if EnvValue(env, "CLAUDE_CONFIG_DIR") != CanonicalDir(extDir) {
		t.Fatalf("expected CLAUDE_CONFIG_DIR=%q, got %q", CanonicalDir(extDir), EnvValue(env, "CLAUDE_CONFIG_DIR"))
	}

	// Sync skips linked claude target; gc --logout does not run logout on external dir.
	rep, err := svc.SyncProfileAssets(ctx, SyncOptions{Provider: "claude", From: "default", Targets: []string{"work"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Results[0].Error, "skipped linked") {
		t.Fatalf("expected sync to skip linked claude account: %#v", rep.Results[0])
	}
}
