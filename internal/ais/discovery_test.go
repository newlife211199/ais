package ais

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestScanInstalledFindsKnownCLIsAndNativeAgySlots(t *testing.T) {
	if !agySlotPattern.MatchString("agy10") || agySlotPattern.MatchString("agy1") || agySlotPattern.MatchString("agy02") {
		t.Fatal("native agy slot numbering is invalid")
	}
	home := t.TempDir()
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	put(t, native, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "opencode", "ollama"} {
		path := filepath.Join(bin, name)
		put(t, path, "#!/bin/sh\nexit 0\n")
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	wrapper := filepath.Join(bin, "agy2")
	put(t, wrapper, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-2 \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home, ".gemini", "antigravity-cli-2", "antigravity-oauth-token")
	put(t, token, "fixture")
	found := scanInstalled(home, bin, "")
	for _, name := range []string{"agy", "agy2", "codex", "opencode", "ollama"} {
		if !hasDiscovered(found, name) {
			t.Errorf("missing %s", name)
		}
	}
	if !canLinkAgySlot(found, "agy2") {
		t.Fatal("safe existing agy slot not linkable")
	}
	put(t, wrapper, "#!/bin/sh\nexec "+native+" --app_data_dir=antigravity-cli-2 \"$@\"\n")
	if canLinkAgySlot(scanInstalled(home, bin, ""), "agy2") {
		t.Fatal("wrapper without file mode accepted")
	}
}

func TestLinkedAgyUsesExistingRootWithoutCopyingToken(t *testing.T) {
	a, out := testApp(t)
	home := a.home
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$1" = --app_data_dir=antigravity-cli-2 ] && [ "$2" = models ]; then exit 0; fi
exit 41
`
	put(t, native, script)
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(bin, "opencode"), "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "opencode"), 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(bin, "agy2")
	put(t, wrapper, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-2 \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home, ".gemini", "antigravity-cli-2", "antigravity-oauth-token")
	put(t, token, "FIXTURE-ORIGINAL")
	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	a.login = func(context.Context, adapter, string, []string) error {
		t.Fatal("linked account invoked OAuth")
		return nil
	}
	if err := a.run(context.Background(), []string{"add", "agy", "agy2"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.Find("agy", "agy2")
	if !ok {
		t.Fatal("link not registered")
	}
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	provider, _ := adapterFor("agy")
	env, err := provider.Environment(a.env, root)
	if err != nil {
		t.Fatal(err)
	}
	args, err := provider.NativeArgs(root, env, []string{"models"})
	if err != nil || len(args) != 2 || args[0] != "--app_data_dir=antigravity-cli-2" {
		t.Fatal("wrong native root", args, err)
	}
	if b, err := os.ReadFile(token); err != nil || string(b) != "FIXTURE-ORIGINAL" {
		t.Fatal("existing token changed")
	}
	if _, err := os.Stat(filepath.Join(root, "antigravity-oauth-token")); !os.IsNotExist(err) {
		t.Fatal("token copied into AIS")
	}
	if err := a.run(context.Background(), []string{"ls"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Detected AI:") || !hasDiscovered(a.installed(), "opencode") || !hasDiscovered(a.installed(), "agy2") {
		t.Fatal("installed inventory not summarized by ais ls")
	}
	if strings.Contains(out.String(), "Installed AI detected") {
		t.Fatal("ais ls should leave full installation paths to doctor")
	}
	if !strings.Contains(st.Active["agy"], "agy2") {
		t.Fatal("link not selected")
	}
	put(t, native, strings.Replace(script, "1.5.27", "1.5.26", 1))
	wrapper3 := filepath.Join(bin, "agy3")
	put(t, wrapper3, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-3 \"$@\"\n")
	if err := os.Chmod(wrapper3, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(home, ".gemini", "antigravity-cli-3", "antigravity-oauth-token"), "FIXTURE-OTHER")
	if err := a.run(context.Background(), []string{"add", "agy", "agy3"}); err == nil || !strings.Contains(err.Error(), "older than the AIS verified baseline") {
		t.Fatal("unsupported older native version was not rejected", err)
	}
	st, err = a.s.Read()
	if err != nil || len(st.Profiles) != 1 {
		t.Fatal("failed link changed registry", err)
	}
	// Newer agy versions (>= 1.5.27) are accepted.
	script3 := strings.Replace(script, "1.5.27", "1.5.28", 1)
	script3 = strings.Replace(script3, "antigravity-cli-2", "antigravity-cli-3", 1)
	put(t, native, script3)
	if err := a.run(context.Background(), []string{"add", "agy", "agy3"}); err != nil {
		t.Fatalf("newer agy 1.5.28 should be accepted: %v", err)
	}
	st, err = a.s.Read()
	if err != nil || len(st.Profiles) != 2 {
		t.Fatalf("expected 2 profiles after linking agy3 on 1.5.28, got %d (%v)", len(st.Profiles), err)
	}
}

func TestRenamedLinkedAgyStaysRegisteredInDoctorAndKeepsLink(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy adapter requires macOS")
	}
	a, out := testApp(t)
	home := a.home
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$1" = --app_data_dir=antigravity-cli-2 ] && [ "$2" = models ]; then exit 0; fi
exit 41
`
	put(t, native, script)
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(bin, "agy2")
	put(t, wrapper, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-2 \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home, ".gemini", "antigravity-cli-2", "antigravity-oauth-token")
	put(t, token, "FIXTURE-ORIGINAL")
	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	if err := a.run(context.Background(), []string{"add", "agy", "agy2"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"rename", "agy", "agy2", "work"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.Find("agy", "work")
	if !ok {
		t.Fatal("renamed agy profile missing")
	}
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	_, linkedDir, err := agyDataRoot(root, home)
	if err != nil || linkedDir != "antigravity-cli-2" {
		t.Fatalf("linked dir lost after rename: %q, %v", linkedDir, err)
	}
	out.Reset()
	if err := a.run(context.Background(), []string{"doctor"}); err != nil {
		t.Fatal(err)
	}
	doctorOut := out.String()
	if !strings.Contains(doctorOut, "agy2") || !strings.Contains(doctorOut, "[AIS profile registered]") {
		t.Fatalf("doctor did not recognize renamed linked agy2 slot: %s", doctorOut)
	}
	if strings.Contains(doctorOut, "ais add agy agy2") {
		t.Fatalf("doctor suggested re-adding already registered renamed slot: %s", doctorOut)
	}
}

func TestDiscoverAccountsFindsArbitraryCodexAndAgyWithoutNameRegex(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	nativeAgy := filepath.Join(bin, "agy")
	put(t, nativeAgy, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(nativeAgy, 0700); err != nil {
		t.Fatal(err)
	}
	nativeCodex := filepath.Join(bin, "codex")
	put(t, nativeCodex, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(nativeCodex, 0700); err != nil {
		t.Fatal(err)
	}

	// Custom Codex directories with 0755 dir + 0600 auth.json, plus alias and wrapper.
	codexB := filepath.Join(home, ".codex-account-b")
	if err := os.MkdirAll(codexB, 0755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(codexB, "auth.json"), "{}")
	codexCustom := filepath.Join(home, "my-codex-work")
	if err := os.MkdirAll(codexCustom, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(codexCustom, "auth.json"), "{}")
	put(t, filepath.Join(home, ".zshrc"), "alias codex2='CODEX_HOME=\"$HOME/.codex-account-b\" codex'\n")
	codexWrap := filepath.Join(bin, "codex-work")
	put(t, codexWrap, "#!/bin/sh\nexport CODEX_HOME=\""+codexCustom+"\"\nexec "+nativeCodex+" \"$@\"\n")
	if err := os.Chmod(codexWrap, 0700); err != nil {
		t.Fatal(err)
	}

	// Arbitrary Antigravity directory and wrapper not matching ^agy[2-9]...$.
	agyCustom := filepath.Join(home, ".gemini", "my-custom-agy")
	if err := os.MkdirAll(agyCustom, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(agyCustom, "antigravity-oauth-token"), "fixture")
	agyWrap := filepath.Join(bin, "agy-work")
	put(t, agyWrap, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+nativeAgy+" --app_data_dir=my-custom-agy \"$@\"\n")
	if err := os.Chmod(agyWrap, 0700); err != nil {
		t.Fatal(err)
	}

	found := discoverAccounts(home, bin, "")
	byDir := map[string]discoveredAccount{}
	for _, acc := range found {
		byDir[acc.DataDir] = acc
	}
	if len(byDir) != 3 {
		t.Fatalf("expected 3 deduplicated accounts, got %d: %#v", len(byDir), found)
	}
	if acc, ok := byDir[canonicalDir(codexB)]; !ok || acc.Provider != "codex" || acc.SuggestedName != "codex2" || acc.PermissionOK {
		t.Fatalf("unexpected codex-account-b discovery: %#v", acc)
	}
	if acc, ok := byDir[canonicalDir(codexCustom)]; !ok || acc.Provider != "codex" || acc.SuggestedName != "codex-work" || !acc.PermissionOK {
		t.Fatalf("unexpected custom codex discovery: %#v", acc)
	}
	if acc, ok := byDir[canonicalDir(agyCustom)]; !ok || acc.Provider != "agy" || acc.SuggestedName != "agy-work" || !acc.PermissionOK {
		t.Fatalf("unexpected custom agy discovery: %#v", acc)
	}
}

func TestLinkArbitraryAgyDirectoryAndDoctorReport(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy adapter requires macOS")
	}
	a, out := testApp(t)
	home := a.home
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$1" = --app_data_dir=my-custom-agy ] && [ "$2" = models ]; then exit 0; fi
exit 41
`
	put(t, native, script)
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	agyCustom := filepath.Join(home, ".gemini", "my-custom-agy")
	if err := os.MkdirAll(agyCustom, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(agyCustom, "antigravity-oauth-token"), "FIXTURE-CUSTOM-AGY")
	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	if err := a.run(context.Background(), []string{"add", "agy", "custom_profile", "--from", agyCustom}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.Find("agy", "custom_profile")
	if !ok {
		t.Fatal("custom_profile not registered")
	}
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	_, linkedDir, err := agyDataRoot(root, home)
	if err != nil || linkedDir != "my-custom-agy" {
		t.Fatalf("agyDataRoot = %q, %v", linkedDir, err)
	}
	out.Reset()
	if err := a.run(context.Background(), []string{"doctor"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "AIS profile registered as custom_profile") {
		t.Fatalf("doctor did not show registered discovered agy account: %s", out.String())
	}
}

func TestAddUnlinkedAgySlotNameFallsBackToNewOAuthProfile(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy adapter requires macOS")
	}
	a, _ := testApp(t)
	home := a.home
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	put(t, native, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	// An agy7 wrapper exists without a verified token file, so agy7 is not linkable.
	wrapper := filepath.Join(bin, "agy7")
	put(t, wrapper, "#!/bin/sh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-7 \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	loginCalled := false
	a.login = func(_ context.Context, p adapter, root string, _ []string) error {
		loginCalled = true
		if p.ID != "agy" {
			t.Fatalf("unexpected provider %q", p.ID)
		}
		put(t, filepath.Join(root, "antigravity-oauth-token"), "FIXTURE-NEW-AGY7")
		return nil
	}
	if err := a.run(context.Background(), []string{"add", "agy", "agy7"}); err != nil {
		t.Fatal(err)
	}
	if !loginCalled {
		t.Fatal("expected OAuth login for non-linkable agy7 profile")
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.Find("agy", "agy7")
	if !ok {
		t.Fatal("agy7 profile not registered")
	}
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	dataRoot, linkedDir, err := agyDataRoot(root, home)
	if err != nil || linkedDir != "" || dataRoot != root {
		t.Fatalf("expected isolated OAuth root, got (%q, %q, %v)", dataRoot, linkedDir, err)
	}
}


func TestDiscoverAndLinkExternalClaudeAccounts(t *testing.T) {
	a, out := testApp(t)
	home := a.home
	bin := t.TempDir()
	claudeWork := filepath.Join(home, ".claude-work")
	if err := os.MkdirAll(claudeWork, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(claudeWork, ".claude.json"), `{"oauthAccount":{"emailAddress":"work@claude.ai"}}`)

	claudeCustom := filepath.Join(home, "custom-claude-team")
	if err := os.MkdirAll(claudeCustom, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(claudeCustom, ".credentials.json"), "FIXTURE-CLAUDE-CRED")
	put(t, filepath.Join(home, ".zshrc"), "alias claude-team='CLAUDE_CONFIG_DIR=\"$HOME/custom-claude-team\" claude'\n")

	nativeClaude := filepath.Join(bin, "claude")
	put(t, nativeClaude, `#!/bin/sh
if [ "$1" = --version ]; then echo '2.1.334 (Claude Code)'; exit 0; fi
if [ "$1" = auth ] && [ "$2" = status ]; then
  if [ "$CLAUDE_CONFIG_DIR" = "`+canonicalDir(claudeWork)+`" ]; then
    echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}'
    exit 0
  fi
  exit 1
fi
exit 0
`)
	if err := os.Chmod(nativeClaude, 0700); err != nil {
		t.Fatal(err)
	}

	found := discoverAccounts(home, bin, "")
	var sawWork, sawTeam bool
	for _, acc := range found {
		if acc.Provider == "claude" && acc.DataDir == canonicalDir(claudeWork) {
			sawWork = true
		}
		if acc.Provider == "claude" && acc.DataDir == canonicalDir(claudeCustom) && acc.SuggestedName == "claude-team" {
			sawTeam = true
		}
	}
	if !sawWork || !sawTeam {
		t.Fatalf("expected both external claude accounts discovered, got %#v", found)
	}

	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	if err := a.run(context.Background(), []string{"add", "claude", "work_ext", "--from", claudeWork}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := a.run(context.Background(), []string{"doctor", "--auth"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "claude / work_ext: native OAuth status authenticated") {
		t.Fatalf("unexpected doctor --auth output: %s", out.String())
	}
}
