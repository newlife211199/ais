package main

import (
	"ais/core"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func makeTestDesktopService(t *testing.T, withFixtures bool) (*AISDesktopService, string, string) {
	t.Helper()
	home := t.TempDir()
	aisRoot := filepath.Join(home, ".ais")
	st, err := core.OpenStore(aisRoot)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if withFixtures {
		agyScript := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$2" = usage ] && [ "$3" = --json ]; then
  if [ ! -f "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token" ]; then exit 1; fi
  if grep -q "EXPIRED" "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token"; then exit 2; fi
  if grep -q "DEPLETED" "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token"; then
    echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.0},{"name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.0}]}]}}}'
    exit 0
  fi
  echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.779,"reset_time":"2026-12-10T21:00:00Z"},{"name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.872,"reset_time":"2026-12-15T10:00:00Z"}]},{"name":"Claude and GPT models","buckets":[{"name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.95},{"name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.88}]}]}}}'
  exit 0
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(agyScript), 0700); err != nil {
			t.Fatal(err)
		}
		codexScript := `#!/usr/bin/env python3
import json, os, sys
if sys.argv[1:] == ['--version']:
    print('codex-cli 0.172.0')
    sys.exit(0)
if sys.argv[1:] == ['login', 'status']:
    print('Logged in using ChatGPT')
    sys.exit(0)
if sys.argv[1:] == ['app-server', '--stdio']:
    for line in sys.stdin:
        req = json.loads(line)
        if req.get('method') == 'initialize':
            print(json.dumps({'id': req['id'], 'result': {}}), flush=True)
        elif req.get('method') == 'account/rateLimits/read':
            print(json.dumps({'id': req['id'], 'result': {'rateLimits': {'limitId': 'codex', 'primary': {'usedPercent': 0, 'windowDurationMins': 300}, 'secondary': {'usedPercent': 0, 'windowDurationMins': 10080}}}}), flush=True)
            sys.exit(0)
`
		if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(codexScript), 0700); err != nil {
			t.Fatal(err)
		}
		claudeScript := `#!/bin/sh
if [ "$1" = --version ]; then echo '2.1.334 (Claude Code)'; exit 0; fi
if [ "$1" = auth ] && [ "$2" = status ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}'; exit 0; fi
python3 -c '
import sys
sys.stdout.write("> ")
sys.stdout.flush()
while True:
    line = sys.stdin.readline()
    if not line:
        break
    if "/usage" in line:
        sys.stdout.write("Current session\r\n22% used\r\nResets in 2h\r\nCurrent week (all models)\r\n40% used\r\nResets in 4d\r\n")
        sys.stdout.flush()
    elif "/exit" in line:
        break
'
`
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(claudeScript), 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"HOME=" + home, "AIS_HOME=" + aisRoot, "PATH=" + bin + ":/bin:/usr/bin"}
	svc := core.NewService(st, home, env, "", func(context.Context, core.Adapter, string, []string) error {
		return nil
	})
	d := NewAISDesktopService(svc, core.DefaultDesktopSettings())
	t.Cleanup(func() { d.shutdown() })
	return d, home, bin
}

func makeJWT(email string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`))
	pay := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":%q}`, email)))
	return hdr + "." + pay + ".sig"
}

func TestDesktopBootstrapEmptyAndSingleAccount(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, false)
	boot, err := d.GetBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if boot.Inventory.RegisteredCount != 0 || boot.Mode != "compact" {
		t.Fatalf("unexpected empty bootstrap: %#v", boot)
	}

	ctx := context.Background()
	if err := d.svc.Store.Update(ctx, func(st *core.State) error {
		st.Profiles = append(st.Profiles, core.Profile{Provider: "codex", Name: "work", ID: strings.Repeat("a", 32)})
		st.Active["codex"] = "work"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d.svc.Store.Root, "profiles", strings.Repeat("a", 32)), 0700); err != nil {
		t.Fatal(err)
	}
	boot, err = d.GetBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if boot.Inventory.RegisteredCount != 1 || boot.Inventory.Active["codex"] != "work" {
		t.Fatalf("unexpected single account bootstrap: %#v", boot.Inventory)
	}
}

func TestDesktopQuickSwitchRenameRemoveAndValidation(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, true)
	ctx := context.Background()

	for i, name := range []string{"work", "personal"} {
		id := strings.Repeat(string(rune('a'+i)), 32)
		root := filepath.Join(d.svc.Store.Root, "profiles", id)
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".ais-profile.json"), []byte(fmt.Sprintf(`{"provider":"codex","name":%q,"id":%q}`, name, id)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := d.svc.Store.Update(ctx, func(st *core.State) error {
			st.Profiles = append(st.Profiles, core.Profile{Provider: "codex", Name: name, ID: id})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Switch success + rapid switch + restore Original CLI ("default")
	for _, target := range []string{"work", "personal", "work", "default", "personal"} {
		inv, err := d.SwitchAccount("codex", target)
		if err != nil {
			t.Fatalf("switch %s failed: %v", target, err)
		}
		want := target
		if target == "default" {
			want = ""
		}
		if inv.Active["codex"] != want {
			t.Fatalf("expected active %q, got %q", want, inv.Active["codex"])
		}
	}

	// Invalid switch must preserve prior active state
	if _, err := d.SwitchAccount("codex", "nonexistent"); err == nil {
		t.Fatal("accepted nonexistent profile")
	}
	if _, err := d.SwitchAccount("badprovider", "work"); err == nil {
		t.Fatal("accepted unknown provider")
	}
	if _, err := d.SwitchAccount("codex", "../escape"); err == nil {
		t.Fatal("accepted unsafe profile name")
	}
	inv, err := d.GetState()
	if err != nil || inv.Active["codex"] != "personal" {
		t.Fatalf("active state changed after failed switch: %v %#v", err, inv.Active)
	}

	// Rename active account
	inv, err = d.RenameAccount("codex", "personal", "office")
	if err != nil || inv.Active["codex"] != "office" {
		t.Fatalf("rename failed: %v %#v", err, inv.Active)
	}

	// Remove active account
	inv, err = d.RemoveAccount("codex", "office")
	if err != nil || inv.Active["codex"] != "" || inv.RegisteredCount != 1 {
		t.Fatalf("remove failed: %v %#v", err, inv)
	}
}

func TestDesktopDuplicateIdentityUsageErrorsAndScale(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy fixture test requires darwin")
	}
	d, home, _ := makeTestDesktopService(t, true)
	ctx := context.Background()

	// Create 60 profiles across providers including duplicate identities, depleted, expired, and unlinked.
	sharedToken := fmt.Sprintf(`{"id_token":%q}`, makeJWT("shared@example.com"))
	expiredToken := `EXPIRED`
	depletedToken := fmt.Sprintf(`DEPLETED {"id_token":%q}`, makeJWT("zero@example.com"))

	if err := d.svc.Store.Update(ctx, func(st *core.State) error {
		for i := 0; i < 30; i++ {
			id := fmt.Sprintf("%032x", i+1)
			name := fmt.Sprintf("agy%02d", i+1)
			root := filepath.Join(d.svc.Store.Root, "profiles", id)
			if err := os.MkdirAll(root, 0700); err != nil {
				return err
			}
			tok := sharedToken
			if i == 1 {
				tok = expiredToken
			} else if i == 2 {
				tok = depletedToken
			} else if i > 2 {
				tok = fmt.Sprintf(`{"id_token":%q}`, makeJWT(fmt.Sprintf("user%d@example.com", i)))
			}
			if err := os.WriteFile(filepath.Join(root, "antigravity-oauth-token"), []byte(tok), 0600); err != nil {
				return err
			}
			st.Profiles = append(st.Profiles, core.Profile{Provider: "agy", Name: name, ID: id})
			if i == 0 {
				st.Active["agy"] = name
			}
		}
		for i := 0; i < 30; i++ {
			id := fmt.Sprintf("%032x", i+100)
			name := fmt.Sprintf("cdx%02d", i+1)
			root := filepath.Join(d.svc.Store.Root, "profiles", id)
			if err := os.MkdirAll(root, 0700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte(fmt.Sprintf(`{"email":"cdx%d@example.com"}`, i)), 0600); err != nil {
				return err
			}
			st.Profiles = append(st.Profiles, core.Profile{Provider: "codex", Name: name, ID: id})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Add a second agy profile sharing shared@example.com
	idDup := strings.Repeat("f", 32)
	rootDup := filepath.Join(d.svc.Store.Root, "profiles", idDup)
	if err := os.MkdirAll(rootDup, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDup, "antigravity-oauth-token"), []byte(sharedToken), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.svc.Store.Update(ctx, func(st *core.State) error {
		st.Profiles = append(st.Profiles, core.Profile{Provider: "agy", Name: "agy-dup", ID: idDup})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Unlinked ~/.codex-extra
	unlinkedDir := filepath.Join(home, ".codex-extra")
	if err := os.MkdirAll(unlinkedDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unlinkedDir, "auth.json"), []byte(`{"email":"ext@example.com"}`), 0600); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	boot, err := d.GetBootstrap()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if boot.Inventory.RegisteredCount != 61 {
		t.Fatalf("expected 61 profiles, got %d", boot.Inventory.RegisteredCount)
	}
	t.Logf("61-profile bootstrap took %v", elapsed)

	// Verify duplicate identity detection without exposing tokens
	var agyGroup ProviderGroupDTO
	for _, g := range boot.Inventory.Groups {
		if g.Provider == "agy" {
			agyGroup = g
		}
	}
	dupCount := 0
	for _, r := range agyGroup.Registered {
		if r.DuplicateIdentity {
			dupCount++
		}
	}
	if dupCount != 2 {
		t.Fatalf("expected 2 duplicate-identity agy profiles, got %d", dupCount)
	}

	// Test partial usage errors + depleted 0% + claude unsupported
	entryOK, err := d.RefreshAccountUsage("agy", "agy01", 0, "")
	if err != nil || entryOK.Error != "" || len(entryOK.Groups) != 2 {
		t.Fatalf("unexpected healthy usage result: %#v %v", entryOK, err)
	}
	entryZero, err := d.RefreshAccountUsage("agy", "agy03", 0, "")
	if err != nil || entryZero.Error != "" || entryZero.Groups[0].Buckets[0].RemainingFraction != 0 {
		t.Fatalf("unexpected depleted usage result: %#v %v", entryZero, err)
	}
	entryErr, err := d.RefreshAccountUsage("agy", "agy02", 0, "")
	if err != nil || entryErr.Error == "" {
		t.Fatalf("expected per-account error for expired agy02: %#v %v", entryErr, err)
	}
	entryUnsupported, err := d.RefreshAccountUsage("opencode", "max01", 0, "")
	if err != nil || entryUnsupported.Error != "unsupported" {
		t.Fatalf("expected unsupported for opencode: %#v %v", entryUnsupported, err)
	}

	// Verify DoctorReport works through desktop service
	rep, err := d.RunDoctor(false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.RegisteredCnt != 61 {
		t.Fatalf("doctor registered count mismatch: %d", rep.RegisteredCnt)
	}
}

func TestDesktopConcurrentCLIUpdateAndShutdownClean(t *testing.T) {
	beforeGoroutines := runtime.NumGoroutine()
	d, _, _ := makeTestDesktopService(t, false)
	boot, err := d.GetBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	// Simulate CLI updating state.json externally
	if err := d.svc.Store.Update(context.Background(), func(st *core.State) error {
		st.Profiles = append(st.Profiles, core.Profile{Provider: "codex", Name: "cli-added", ID: strings.Repeat("b", 32)})
		st.Active["codex"] = "cli-added"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d.svc.Store.Root, "profiles", strings.Repeat("b", 32)), 0700); err != nil {
		t.Fatal(err)
	}
	d.checkExternalStateChange()
	inv, err := d.GetState()
	if err != nil || inv.Revision <= boot.Inventory.Revision || inv.Active["codex"] != "cli-added" {
		t.Fatalf("external state change not reflected: %v %#v", err, inv)
	}
	d.shutdown()
	time.Sleep(20 * time.Millisecond)
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > beforeGoroutines+2 {
		t.Fatalf("potential goroutine leak: before=%d after=%d", beforeGoroutines, afterGoroutines)
	}
}

func TestAugmentDesktopPathFindsLocalBinPreservingPrecedence(t *testing.T) {
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(localBin, 0700); err != nil {
		t.Fatal(err)
	}
	env := augmentDesktopPath([]string{"HOME=" + home, "PATH=/usr/bin:/bin"}, home)
	gotPath := core.EnvValue(env, "PATH")
	parts := strings.Split(gotPath, string(os.PathListSeparator))
	if len(parts) < 3 || parts[0] != "/usr/bin" || parts[1] != "/bin" {
		t.Fatalf("existing PATH order was not preserved: %q", gotPath)
	}
	foundLocal := false
	for _, p := range parts {
		if p == localBin {
			foundLocal = true
			break
		}
	}
	if !foundLocal {
		t.Fatalf("augmented PATH missing ~/.local/bin: %q", gotPath)
	}

	// Host Antigravity IDE/Agent session vars must not block multi-account usage checks,
	// while unrelated user API key overrides must remain preserved.
	hostEnv := augmentDesktopPath([]string{
		"HOME=" + home,
		"PATH=/usr/bin:/bin",
		"ANTIGRAVITY_AGENT=1",
		"ANTIGRAVITY_APP_DATA_DIR=antigravity-cli-6",
		"GEMINI_API_KEY=keep-for-rejection",
	}, home)
	if core.EnvValue(hostEnv, "ANTIGRAVITY_APP_DATA_DIR") != "" {
		t.Fatalf("expected ANTIGRAVITY_APP_DATA_DIR to be stripped when launched from Antigravity host")
	}
	if core.EnvValue(hostEnv, "GEMINI_API_KEY") != "keep-for-rejection" {
		t.Fatalf("unexpectedly stripped explicit GEMINI_API_KEY")
	}
}

func TestLoginStreamScannerAndURLValidation(t *testing.T) {
	var gotURL string
	var gotNeedsInput, gotOpenBrowser bool
	scanner := &loginStreamScanner{
		provider: "agy",
		name:     "agy7",
		onPrompt: func(authURL string, needsInput, openBrowser bool) {
			gotURL = authURL
			gotNeedsInput = needsInput
			gotOpenBrowser = openBrowser
		},
	}
	sample := "Open this link in a browser to log in with Google:\n\n  https://accounts.google.com/o/oauth2/auth?client_id=123&state=abc\n\nThen paste the authorization code, or the full URL of the page you land on, and press Enter:\n"
	if _, err := scanner.Write([]byte(sample)); err != nil {
		t.Fatal(err)
	}
	if gotURL != "https://accounts.google.com/o/oauth2/auth?client_id=123&state=abc" || !gotNeedsInput || !gotOpenBrowser {
		t.Fatalf("unexpected scanner prompt result: url=%q needsInput=%v openBrowser=%v", gotURL, gotNeedsInput, gotOpenBrowser)
	}

	d, _, _ := makeTestDesktopService(t, false)
	if err := d.OpenExternalURL("http://insecure.example.com"); err == nil {
		t.Fatal("accepted non-https URL")
	}
	if err := d.OpenExternalURL("javascript:alert(1)"); err == nil {
		t.Fatal("accepted javascript URL")
	}
	if err := d.SubmitLoginInput("bad\ncode"); err == nil {
		t.Fatal("accepted newline in login input")
	}
}

func TestStartAddOrLoginInteractiveStdinDoesNotDeadlock(t *testing.T) {
	home := t.TempDir()
	aisRoot := filepath.Join(home, ".ais")
	st, err := core.OpenStore(aisRoot)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	// Simulate codex interactive login that prints URL and reads 1 line from stdin before creating auth.
	codexScript := `#!/bin/sh
if [ "$1" = --version ]; then echo 'codex-cli 0.172.0'; exit 0; fi
if [ "$1" = login ] && [ "$2" = status ]; then
  if [ -f "$CODEX_HOME/fixture-auth" ]; then echo 'Logged in using ChatGPT'; exit 0; fi
  exit 1
fi
if [ "$1" = login ]; then
  echo "Open https://auth.openai.com/oauth/authorize?state=test"
  echo "Paste code here:"
  IFS= read -r code
  if [ "$code" = "my-auth-code" ]; then
    echo "ok" > "$CODEX_HOME/fixture-auth"
    chmod 600 "$CODEX_HOME/fixture-auth"
    exit 0
  fi
  exit 1
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(codexScript), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "AIS_HOME=" + aisRoot, "PATH=" + bin + ":/bin:/usr/bin"}
	svc := core.NewService(st, home, env, "", nil)
	d := NewAISDesktopService(svc, core.DefaultDesktopSettings())
	t.Cleanup(func() { d.shutdown() })

	if err := d.StartAddOrLogin("codex", "interactive-test", false, ""); err != nil {
		t.Fatal(err)
	}
	// Wait briefly until loginStdin is ready, then submit code.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := d.SubmitLoginInput("my-auth-code"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Wait for profile commit in state.json (proves c.Run() exited without deadlocking on stdin EOF).
	deadline = time.Now().Add(5 * time.Second)
	committed := false
	for time.Now().Before(deadline) {
		inv, err := d.GetState()
		if err == nil && inv.RegisteredCount == 1 {
			committed = true
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !committed {
		t.Fatal("interactive login did not complete and commit profile (possible stdin deadlock)")
	}
}

func TestDefaultAgyCLIUsesProviderNameAndProbesUsage(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy requires darwin")
	}
	d, home, _ := makeTestDesktopService(t, true)
	id := strings.Repeat("d", 32)
	if err := d.svc.Store.Update(context.Background(), func(st *core.State) error {
		root := filepath.Join(d.svc.Store.Root, "profiles", id)
		if err := os.MkdirAll(root, 0700); err != nil {
			return err
		}
		tok := fmt.Sprintf(`{"id_token":%q}`, makeJWT("agy2@example.com"))
		if err := os.WriteFile(filepath.Join(root, "antigravity-oauth-token"), []byte(tok), 0600); err != nil {
			return err
		}
		st.Profiles = append(st.Profiles, core.Profile{Provider: "agy", Name: "agy2", ID: id})
		st.Active["agy"] = "agy2"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Native default CLI dir ~/.gemini/antigravity-cli (mode 0755) with 0600 token file.
	defDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(defDir, 0755); err != nil {
		t.Fatal(err)
	}
	defTok := fmt.Sprintf(`{"id_token":%q}`, makeJWT("orig@example.com"))
	if err := os.WriteFile(filepath.Join(defDir, "antigravity-oauth-token"), []byte(defTok), 0600); err != nil {
		t.Fatal(err)
	}

	inv, err := d.GetState()
	if err != nil {
		t.Fatal(err)
	}
	var agyDef *AccountDTO
	for _, g := range inv.Groups {
		if g.Provider == "agy" {
			agyDef = g.Default
		}
	}
	if agyDef == nil {
		t.Fatal("expected agy default entry")
	}
	if agyDef.DisplayName != "agy" || agyDef.Name != "default" || !agyDef.IsDefaultDir {
		t.Fatalf("unexpected default display metadata: %#v", agyDef)
	}

	if err := d.RefreshAllUsage(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cache, cacheErr := d.svc.Store.ReadUsageCache()
		if cacheErr == nil {
			if entry, ok := cache.Entries["agy:default"]; ok && entry.Error == "" && len(entry.Groups) > 0 {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	boot, err := d.GetBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := boot.Usage["agy:default"]
	if !ok || entry.Error != "" || len(entry.Groups) == 0 {
		t.Fatalf("expected cached agy:default usage in bootstrap, got ok=%v entry=%#v", ok, entry)
	}

	single, err := d.RefreshAccountUsage("agy", "default", int(core.AccountDefault), "")
	if err != nil {
		t.Fatal(err)
	}
	if single.Error != "" || len(single.Groups) == 0 {
		t.Fatalf("expected single refresh for agy default to succeed, got %#v", single)
	}
}

func TestBackgroundAndTopBarBehavior(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, false)

	// Default settings enable both top bar / tray and running in background on close.
	if !d.shouldHideOnClose() {
		t.Fatal("expected shouldHideOnClose to default to true")
	}
	if d.isQuitting() {
		t.Fatal("expected isQuitting to initially be false")
	}

	// CloseWindow should hide without shutting down rootCtx when RunInBackground is true.
	d.CloseWindow()
	if d.rootCtx.Err() != nil {
		t.Fatal("CloseWindow should not shut down service while RunInBackground is enabled")
	}
	if d.isQuitting() {
		t.Fatal("CloseWindow should not mark quitting while RunInBackground is enabled")
	}

	// ShowWindow should restore visible state without cancelling rootCtx.
	d.ShowWindow()
	if d.rootCtx.Err() != nil {
		t.Fatal("ShowWindow should keep service running")
	}

	// Disabling RunInBackground causes CloseWindow to perform a real exit.
	cfg := d.settings
	cfg.RunInBackground = false
	cfg.ShowInMenuBar = false
	saved, err := d.SaveSettings(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if saved.RunInBackground || saved.ShowInMenuBar {
		t.Fatalf("expected toggles to save as false, got %#v", saved)
	}
	if d.shouldHideOnClose() {
		t.Fatal("expected shouldHideOnClose to be false when RunInBackground is disabled")
	}

	d.CloseWindow()
	if !d.isQuitting() {
		t.Fatal("CloseWindow should mark quitting when RunInBackground is disabled")
	}
	if d.rootCtx.Err() == nil {
		t.Fatal("CloseWindow should shut down service when RunInBackground is disabled")
	}
}

func TestSetWindowModePreservesDefaultExpandedMode(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, false)
	if d.mode != "compact" || d.settings.DefaultMode != "compact" {
		t.Fatalf("expected initial mode and defaultMode to be compact, got mode=%q default=%q", d.mode, d.settings.DefaultMode)
	}
	cfg, err := d.SetWindowMode("mini")
	if err != nil {
		t.Fatal(err)
	}
	if d.mode != "mini" {
		t.Fatalf("expected active mode to switch to mini, got %q", d.mode)
	}
	if cfg.DefaultMode != "compact" {
		t.Fatalf("expected SetWindowMode not to overwrite DefaultMode, got %q", cfg.DefaultMode)
	}
}


func TestDesktopRetainedRootsListAndClean(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, true)
	profilesDir := filepath.Join(d.svc.Store.Root, "profiles")
	if err := core.PrivateDir(profilesDir); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("b", 32)
	dir := filepath.Join(profilesDir, id)
	if err := core.PrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ais-profile.json"), []byte(`{"provider":"codex","name":"old","id":"`+id+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}

	listed, err := d.GetRetainedRoots()
	if err != nil {
		t.Fatal(err)
	}
	if listed.TotalCount != 1 || listed.TotalBytes <= 0 {
		t.Fatalf("unexpected GetRetainedRoots: %#v", listed)
	}

	cleaned, err := d.CleanRetainedRoots(false)
	if err != nil {
		t.Fatal(err)
	}
	if cleaned.DeletedCount != 1 || len(cleaned.Errors) != 0 {
		t.Fatalf("unexpected CleanRetainedRoots: %#v", cleaned)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("retained dir still exists: %v", err)
	}
}

func TestTerminalLauncherScriptEscapingAndXDG(t *testing.T) {
	d, _, bin := makeTestDesktopService(t, false)
	ocPath := filepath.Join(bin, "opencode")
	curPath := filepath.Join(bin, "cursor-agent")
	for _, p := range []string{ocPath, curPath} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}

	if err := d.svc.Store.Update(context.Background(), func(st *core.State) error {
		id := strings.Repeat("e", 32)
		if err := core.PrivateDir(filepath.Join(d.svc.Store.Root, "profiles", id)); err != nil {
			return err
		}
		st.Profiles = append(st.Profiles, core.Profile{Provider: "opencode", Name: "oc-work", ID: id})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	spec, err := resolveTerminalLaunchSpec(d.svc, "opencode", "auth-login", "oc-work")
	if err != nil {
		t.Fatal(err)
	}
	scriptPath, err := writeCommandLauncherScript(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(scriptPath)) }()
	raw, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if !strings.Contains(body, "export XDG_DATA_HOME=") || !strings.Contains(body, "'auth' 'login' '--standalone'") {
		t.Fatalf("unexpected opencode launcher script:\n%s", body)
	}

	curSpec, err := resolveTerminalLaunchSpec(d.svc, "cursor", "login", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(curSpec.args) != 1 || curSpec.args[0] != "login" {
		t.Fatalf("unexpected cursor spec: %#v", curSpec)
	}

	if _, err := resolveTerminalLaunchSpec(d.svc, "opencode", "rm -rf /", ""); err == nil {
		t.Fatal("accepted unallowlisted terminal action")
	}
}


func TestDesktopAccountMetaBestSwitchAndLaunchEnv(t *testing.T) {
	d, _, _ := makeTestDesktopService(t, true)
	ctx := context.Background()

	idLow := strings.Repeat("a", 32)
	idHigh := strings.Repeat("b", 32)
	if err := d.svc.Store.Update(ctx, func(st *core.State) error {
		st.Profiles = append(st.Profiles,
			core.Profile{Provider: "codex", Name: "low", ID: idLow},
			core.Profile{Provider: "codex", Name: "high", ID: idHigh},
		)
		st.Active["codex"] = "low"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{idLow, idHigh} {
		if err := core.PrivateDir(filepath.Join(d.svc.Store.Root, "profiles", id)); err != nil {
			t.Fatal(err)
		}
	}

	// Save & migrate metadata across rename and delete.
	inv, err := d.SaveAccountMeta("codex", "low", "Team", "Backup key")
	if err != nil {
		t.Fatal(err)
	}
	var foundTag string
	for _, g := range inv.Groups {
		if g.Provider == "codex" {
			for _, r := range g.Registered {
				if r.Name == "low" {
					foundTag = r.Tag
				}
			}
		}
	}
	if foundTag != "Team" {
		t.Fatalf("expected Tag=Team, got %q", foundTag)
	}

	// Populate usage cache so SwitchBestAccount picks "high".
	if err := d.svc.Store.UpdateUsageCache(ctx, func(c *core.UsageCache) error {
		c.Entries[core.UsageCacheKey("codex", core.AccountRegistered, "low", "")] = core.CachedAccountUsage{
			Provider: "codex", Name: "low", Kind: core.AccountRegistered, UpdatedAt: time.Now().UTC(),
			Groups: []core.QuotaGroup{{Name: "Codex", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.2}, {Window: "weekly", RemainingFraction: 0.5}}}},
		}
		c.Entries[core.UsageCacheKey("codex", core.AccountRegistered, "high", "")] = core.CachedAccountUsage{
			Provider: "codex", Name: "high", Kind: core.AccountRegistered, UpdatedAt: time.Now().UTC(),
			Groups: []core.QuotaGroup{{Name: "Codex", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.9}, {Window: "weekly", RemainingFraction: 0.8}}}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	inv, err = d.SwitchBestAccount("codex")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Active["codex"] != "high" {
		t.Fatalf("expected SwitchBestAccount to pick high, got %q", inv.Active["codex"])
	}

	// Verify SwitchBestAccount supports claude profiles too.
	cLowID := strings.Repeat("e", 32)
	cHighID := strings.Repeat("f", 32)
	if err := d.svc.Store.Update(ctx, func(st *core.State) error {
		st.Profiles = append(st.Profiles,
			core.Profile{Provider: "claude", Name: "clow", ID: cLowID},
			core.Profile{Provider: "claude", Name: "chigh", ID: cHighID},
		)
		st.Active["claude"] = "clow"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, cid := range []string{cLowID, cHighID} {
		if err := os.MkdirAll(filepath.Join(d.svc.Store.Root, "profiles", cid), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.svc.Store.UpdateUsageCache(ctx, func(c *core.UsageCache) error {
		c.Entries[core.UsageCacheKey("claude", core.AccountRegistered, "clow", "")] = core.CachedAccountUsage{
			Provider: "claude", Name: "clow", Kind: core.AccountRegistered, UpdatedAt: time.Now().UTC(),
			Groups: []core.QuotaGroup{{Name: "Claude", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.15}, {Window: "weekly", RemainingFraction: 0.40}}}},
		}
		c.Entries[core.UsageCacheKey("claude", core.AccountRegistered, "chigh", "")] = core.CachedAccountUsage{
			Provider: "claude", Name: "chigh", Kind: core.AccountRegistered, UpdatedAt: time.Now().UTC(),
			Groups: []core.QuotaGroup{{Name: "Claude", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.92}, {Window: "weekly", RemainingFraction: 0.85}}}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	inv, err = d.SwitchBestAccount("claude")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Active["claude"] != "chigh" {
		t.Fatalf("expected SwitchBestAccount to pick claude chigh, got %q", inv.Active["claude"])
	}
	claudeEntry, err := d.RefreshAccountUsage("claude", "chigh", 0, "")
	if err != nil || claudeEntry.Error != "" || len(claudeEntry.Groups) == 0 || claudeEntry.Groups[0].Buckets[0].RemainingFraction != 0.78 {
		t.Fatalf("expected valid claude quota from desktop refresh: %#v %v", claudeEntry, err)
	}

	// Check launch env & terminal spec for codex profile and default.
	envStr, err := d.GetAccountLaunchEnv("codex", "high")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(envStr, "export CODEX_HOME=") || !strings.Contains(envStr, idHigh) {
		t.Fatalf("unexpected launch env: %q", envStr)
	}
	defEnvStr, err := d.GetAccountLaunchEnv("codex", "default")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(defEnvStr, "unset CODEX_HOME") {
		t.Fatalf("unexpected default launch env: %q", defEnvStr)
	}
	spec, err := resolveTerminalLaunchSpec(d.svc, "codex", "run", "high")
	if err != nil {
		t.Fatal(err)
	}
	if spec.exports["CODEX_HOME"] == "" {
		t.Fatalf("expected CODEX_HOME in terminal launch spec: %#v", spec)
	}

	// Rename migrates metadata and remove deletes it.
	if _, err := d.RenameAccount("codex", "low", "low2"); err != nil {
		t.Fatal(err)
	}
	meta, err := d.svc.Store.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if meta.Entries[core.ProfileMetaKey("codex", "low2")].Tag != "Team" {
		t.Fatalf("expected metadata migrated on rename: %#v", meta.Entries)
	}
	if _, err := d.RemoveAccount("codex", "low2"); err != nil {
		t.Fatal(err)
	}
	meta, err = d.svc.Store.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := meta.Entries[core.ProfileMetaKey("codex", "low2")]; ok {
		t.Fatalf("expected metadata deleted on remove: %#v", meta.Entries)
	}
}


func TestEvaluateQuotaAlertAndMinQuotaFraction(t *testing.T) {
	groups := []core.QuotaGroup{
		{Name: "Gemini Models", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.8}, {Window: "weekly", RemainingFraction: 0.5}}},
		{Name: "Claude and GPT models", Buckets: []core.QuotaBucket{{Window: "5h", RemainingFraction: 0.15}}},
	}
	minAll, ok := minQuotaFraction(groups, "__all__")
	if !ok || minAll != 0.15 {
		t.Fatalf("expected minAll=0.15, got %v (ok=%v)", minAll, ok)
	}
	minGem, ok := minQuotaFraction(groups, "Gemini Models")
	if !ok || minGem != 0.5 {
		t.Fatalf("expected minGem=0.5, got %v (ok=%v)", minGem, ok)
	}

	// Normal -> Low triggers once.
	st, title, body, notify := evaluateQuotaAlert("", "agy", "google01", 20, 0.15)
	if !notify || st != "low" || !strings.Contains(title, "ANTIGRAVITY") || !strings.Contains(body, "15%") {
		t.Fatalf("expected low alert, got state=%q notify=%v title=%q body=%q", st, notify, title, body)
	}
	// Staying low does not spam.
	st, _, _, notify = evaluateQuotaAlert(st, "agy", "google01", 20, 0.12)
	if notify || st != "low" {
		t.Fatalf("expected no duplicate low alert, got state=%q notify=%v", st, notify)
	}
	// Dropping to 0% triggers depleted once.
	st, _, body, notify = evaluateQuotaAlert(st, "agy", "google01", 20, 0.0)
	if !notify || st != "depleted" || !strings.Contains(body, "0%") {
		t.Fatalf("expected depleted alert, got state=%q notify=%v body=%q", st, notify, body)
	}
	// Reset >= 90% triggers reset once and returns to normal.
	st, _, body, notify = evaluateQuotaAlert(st, "agy", "google01", 20, 0.95)
	if !notify || st != "normal" || !strings.Contains(body, "reset") {
		t.Fatalf("expected reset alert, got state=%q notify=%v body=%q", st, notify, body)
	}
}
