package ais

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestProviderEnvironment(t *testing.T) {
	for _, id := range []string{"codex", "claude"} {
		t.Run(id, func(t *testing.T) {
			p, _ := adapterFor(id)
			env, err := p.environment([]string{"HOME=/original", "PATH=/bin", p.envKey + "=/old"}, "/new")
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(env, "\n")
			if !strings.Contains(joined, "HOME=/original") || !strings.Contains(joined, p.envKey+"=/new") || strings.Contains(joined, "=/old") {
				t.Fatal(joined)
			}
		})
	}
	p, _ := adapterFor("claude")
	if _, err := p.environment([]string{"ANTHROPIC_API_KEY=super-secret"}, "/new"); err == nil || strings.Contains(err.Error(), "super-secret") {
		t.Fatal("unsafe credential precedence")
	}
	p, _ = adapterFor("agy")
	if p.supported() != nil {
		t.Fatal("verified agy directory mode disabled")
	}
}
func TestSeedPreservesConfigWithoutCredentials(t *testing.T) {
	for _, id := range []string{"codex", "claude"} {
		t.Run(id, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			p, _ := adapterFor(id)
			put(t, filepath.Join(src, "skills", "example", "SKILL.md"), "my skill")
			put(t, filepath.Join(src, "hooks", "hook.sh"), "echo hook")
			put(t, filepath.Join(src, "auth.json"), "SECRET")
			put(t, filepath.Join(src, ".credentials.json"), "SECRET")
			put(t, filepath.Join(src, "settings.json"), `{"hooks":{"test":"run"}}`)
			put(t, filepath.Join(src, "config.toml"), "[mcp_servers.test]\ncommand = 'tool'\n")
			put(t, filepath.Join(src, ".claude.json"), `{"oauthAccount":{"emailAddress":"private"},"primaryApiKey":"SECRET","mcpServers":{"tool":{"command":"test"}},"theme":"dark"}`)
			if err := p.seed(src, dst); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"skills/example/SKILL.md", "hooks/hook.sh"} {
				if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range []string{"auth.json", ".credentials.json"} {
				if _, err := os.Stat(filepath.Join(dst, f)); !os.IsNotExist(err) {
					t.Fatalf("credential copied: %s", f)
				}
			}
			if id == "claude" {
				b, e := os.ReadFile(filepath.Join(dst, ".claude.json"))
				if e != nil {
					t.Fatal(e)
				}
				if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), "private") || !strings.Contains(string(b), "mcpServers") || !strings.Contains(string(b), "dark") {
					t.Fatal("bad preference filtering")
				}
			}
		})
	}
}
func TestSnapshotSymlinksAndCycle(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	external := filepath.Join(t.TempDir(), "skill")
	put(t, filepath.Join(external, "SKILL.md"), "linked skill")
	if err := os.Mkdir(filepath.Join(src, "skills"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(src, "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	p, _ := adapterFor("codex")
	if err := p.seed(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, e := os.ReadFile(filepath.Join(dst, "skills", "linked", "SKILL.md")); e != nil || string(b) != "linked skill" {
		t.Fatal("linked asset lost")
	}
	if err := os.Symlink(src, filepath.Join(src, "skills", "cycle")); err != nil {
		t.Fatal(err)
	}
	if err := p.seed(src, t.TempDir()); err == nil {
		t.Fatal("cycle accepted")
	}
}
func TestNativeLookupSkipsSelf(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shim, native := t.TempDir(), t.TempDir()
	if err := os.Symlink(self, filepath.Join(shim, "codex")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(native, "codex")
	put(t, target, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(target, 0700); err != nil {
		t.Fatal(err)
	}
	got, err := findNative("codex", shim+string(os.PathListSeparator)+native, self)
	if err != nil || got != target {
		t.Fatalf("lookup %s %v", got, err)
	}
}

func TestClaudeStatusAcceptsNativeSubscriptionMethod(t *testing.T) {
	p, _ := adapterFor("claude")
	for _, method := range []string{"claude.ai", "oauth_token", "api_key", "third_party", "none"} {
		executable := filepath.Join(t.TempDir(), "claude")
		put(t, executable, "#!/bin/sh\nprintf '%s\\n' '{\"loggedIn\":true,\"authMethod\":\""+method+"\",\"apiProvider\":\"firstParty\"}'\n")
		if err := os.Chmod(executable, 0700); err != nil {
			t.Fatal(err)
		}
		got := p.loggedIn(context.Background(), executable, os.Environ())
		want := method == "claude.ai" || method == "oauth_token"
		if got != want {
			t.Errorf("method %s got %t want %t", method, got, want)
		}
	}
}

func TestNativeLookupSkipsOtherAISInstallation(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	other, native := t.TempDir(), t.TempDir()
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "ais"), b, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("ais", filepath.Join(other, "codex")); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(native, "codex")
	put(t, target, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(target, 0700); err != nil {
		t.Fatal(err)
	}
	got, err := findNative("codex", other+string(os.PathListSeparator)+native, self)
	if err != nil || got != target {
		t.Fatalf("recursive installation selected: %s %v", got, err)
	}
}

func TestCodexStatusRejectsAPIKey(t *testing.T) {
	p, _ := adapterFor("codex")
	for _, tt := range []struct {
		message string
		want    bool
	}{{"Logged in using an API key", false}, {"Logged in using ChatGPT", true}, {"", false}} {
		executable := filepath.Join(t.TempDir(), "codex")
		put(t, executable, "#!/bin/sh\nprintf '%s\\n' '"+tt.message+"' >&2\n")
		if err := os.Chmod(executable, 0700); err != nil {
			t.Fatal(err)
		}
		if got := p.loggedIn(context.Background(), executable, os.Environ()); got != tt.want {
			t.Errorf("status %q got %t", tt.message, got)
		}
	}
}

func TestClaudeConfigCredentialOverrideRejected(t *testing.T) {
	p, _ := adapterFor("claude")
	for _, body := range []string{`{"env":{"ANTHROPIC_API_KEY":"DO-NOT-LOG"}}`, `{"apiKeyHelper":"get-key"}`, `{"env":{"CLAUDE_SECURESTORAGE_CONFIG_DIR":"/shared"}}`} {
		src, dst := t.TempDir(), t.TempDir()
		put(t, filepath.Join(src, "settings.json"), body)
		err := p.seed(src, dst)
		if err == nil {
			t.Error("accepted config auth override")
		} else if strings.Contains(err.Error(), "DO-NOT-LOG") {
			t.Fatal("secret leaked")
		}
	}
}

func TestAgyNativeAccountDirectory(t *testing.T) {
	p, _ := adapterFor("agy")
	if err := p.supported(); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	root := filepath.Join(home, ".ais", "profiles", strings.Repeat("a", 32))
	put(t, filepath.Join(root, ".ais-profile.json"), "{}")
	base := []string{"HOME=" + home, "PATH=/bin", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=0"}
	env, err := p.environment(base, root)
	if err != nil {
		t.Fatal(err)
	}
	if envValue(env, "HOME") != home || envValue(env, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE") != "1" || envValue(env, p.envKey) != root {
		t.Fatal("unsafe native environment")
	}
	args, err := p.nativeArgs(root, env, []string{"--model", "test", "with space"})
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 4 || args[0] != "--app_data_dir=../.ais/profiles/"+strings.Repeat("a", 32) || args[3] != "with space" {
		t.Fatal(args)
	}
	for _, override := range []string{"GEMINI_API_KEY=SECRET", "GOOGLE_APPLICATION_CREDENTIALS=/tmp/secret", "GEMINI_HOME=/other", "ANTIGRAVITY_GEMINI_DIR=/other", "ANTIGRAVITY_APP_DATA_DIR=shared"} {
		if _, err := p.environment(append(base, override), root); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("accepted override %s", strings.Split(override, "=")[0])
		}
	}
	acp, err := p.nativeArgs(root, env, []string{"acp", "--stdio"})
	if err != nil {
		t.Fatal(err)
	}
	if len(acp) != 4 || acp[0] != "acp" || acp[1] != "--gemini-dir="+filepath.Join(home, ".gemini") || acp[2] != "--app-data-dir=../.ais/profiles/"+strings.Repeat("a", 32) || acp[3] != "--stdio" {
		t.Fatal("ACP did not receive isolated root")
	}
	for _, literal := range [][]string{{"app_data_dir"}, {"--", "--app_data_dir=literal"}} {
		if _, err := p.nativeArgs(root, env, literal); err != nil {
			t.Fatalf("rejected positional text %v: %v", literal, err)
		}
	}
	for _, override := range []string{"--app_data_dir=shared", "-app_data_dir=shared", "--app-data-dir=shared", "-app-data-dir=shared", "-gemini-dir=shared"} {
		if _, err := p.nativeArgs(root, env, []string{override}); err == nil {
			t.Fatalf("accepted app data override: %s", override)
		}
	}
}

func TestAgySettingsSnapshotRejectsCredentialFields(t *testing.T) {
	p, _ := adapterFor("agy")
	src, dst := t.TempDir(), t.TempDir()
	put(t, filepath.Join(src, "settings.json"), `{"model":"native","permissions":{"mode":"ask"},"trustedWorkspaces":["/work"]}`)
	put(t, filepath.Join(src, "keybindings.json"), `{"submit":"ctrl-enter"}`)
	put(t, filepath.Join(src, "antigravity-oauth-token"), "SECRET")
	if err := p.seed(src, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, "settings.json"))
	if err != nil || !strings.Contains(string(b), "native") {
		t.Fatal("settings not preserved")
	}
	if _, err := os.Stat(filepath.Join(dst, "keybindings.json")); err != nil {
		t.Fatal("keybindings not preserved")
	}
	if _, err := os.Stat(filepath.Join(dst, "antigravity-oauth-token")); !os.IsNotExist(err) {
		t.Fatal("credential copied")
	}
	put(t, filepath.Join(src, "settings.json"), `{"auth":{"token":"DO-NOT-LOG"}}`)
	if err := p.seed(src, t.TempDir()); err == nil || strings.Contains(err.Error(), "DO-NOT-LOG") {
		t.Fatal("credential settings accepted or leaked")
	}
}

func TestAgyRejectsSymlinkedGeminiBase(t *testing.T) {
	p, _ := adapterFor("agy")
	home := t.TempDir()
	root := filepath.Join(home, ".ais", "profiles", strings.Repeat("e", 32))
	if err := os.Symlink(t.TempDir(), filepath.Join(home, ".gemini")); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home}
	if _, err := p.nativeArgs(root, env, []string{"models"}); err == nil {
		t.Fatal("symlinked native base accepted")
	}
}
