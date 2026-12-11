package ais

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testJWT(t *testing.T, payloadJSON string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	return header + "." + payload + ".signature"
}

func TestIdentityParsingAndSanitization(t *testing.T) {
	jwt := testJWT(t, `{"sub":"123","email":"user.jwt@gmail.com"}`)

	if got := parseAgyIdentity([]byte(`{"id_token_email":"agy.direct@gmail.com","id_token":"` + jwt + `"}`)); got != "agy.direct@gmail.com" {
		t.Fatalf("parseAgyIdentity id_token_email = %q", got)
	}
	if got := parseAgyIdentity([]byte(`{"id_token":"` + jwt + `"}`)); got != "user.jwt@gmail.com" {
		t.Fatalf("parseAgyIdentity id_token = %q", got)
	}
	if got := parseAgyIdentity([]byte(`{"token":{"id_token":"` + jwt + `"}}`)); got != "user.jwt@gmail.com" {
		t.Fatalf("parseAgyIdentity nested token = %q", got)
	}
	if got := parseAgyIdentity([]byte("FIXTURE-NOT-A-REAL-TOKEN")); got != "" {
		t.Fatalf("parseAgyIdentity accepted non-json: %q", got)
	}

	if got := parseCodexIdentity([]byte(`{"tokens":{"id_token":"` + jwt + `","access_token":"secret"}}`)); got != "user.jwt@gmail.com" {
		t.Fatalf("parseCodexIdentity tokens.id_token = %q", got)
	}
	if got := parseCodexIdentity([]byte(`{"account":{"email":"acct@company.com"}}`)); got != "acct@company.com" {
		t.Fatalf("parseCodexIdentity account.email = %q", got)
	}

	if got := parseClaudeIdentity([]byte(`{"oauthAccount":{"emailAddress":"claude@example.com"}}`)); got != "claude@example.com" {
		t.Fatalf("parseClaudeIdentity = %q", got)
	}

	dirtyJWT := testJWT(t, `{"email":"evil\u001b[31m@example.com\n"}`)
	if got := jwtEmailClaim(dirtyJWT); strings.ContainsAny(got, "\x1b\n") || got != "evil[31m@example.com" {
		t.Fatalf("jwtEmailClaim did not sanitize control chars: %q", got)
	}
}

func TestResolveDataDirIdentityRejectsSymlinksAndUnsafeTokenPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions test")
	}
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.json")
	jwt := testJWT(t, `{"email":"secret@example.com"}`)
	put(t, realFile, `{"tokens":{"id_token":"`+jwt+`"}}`)

	// Symlinked auth.json must be rejected.
	symDir := t.TempDir()
	if err := os.Symlink(realFile, filepath.Join(symDir, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if got := resolveDataDirIdentity("codex", symDir); got != "" {
		t.Fatalf("accepted symlinked auth.json: %q", got)
	}

	// World/group-readable auth.json must be rejected.
	pubDir := t.TempDir()
	pubAuth := filepath.Join(pubDir, "auth.json")
	put(t, pubAuth, `{"tokens":{"id_token":"`+jwt+`"}}`)
	if err := os.Chmod(pubAuth, 0644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDataDirIdentity("codex", pubDir); got != "" {
		t.Fatalf("accepted 0644 auth.json: %q", got)
	}
}

func TestMenuListAndUsageShowActualLoggedInAccountsWithoutLeakingToDoctorOrState(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("agy adapter requires macOS")
	}
	a, out := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$2" = usage ] && [ "$3" = --json ]; then printf '%s\n' '`+sampleAgyUsage+`'; exit 0; fi
exit 0
`)
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(bin, "claude"), `#!/bin/sh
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
        sys.stdout.write("Current session\r\n20% used\r\nResets in 2h\r\nCurrent week (all models)\r\n30% used\r\nResets in 3d\r\n")
        sys.stdout.flush()
    elif "/exit" in line:
        break
'
`)
	if err := os.Chmod(filepath.Join(bin, "claude"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}

	// Create registered codex ("work"), registered agy ("google01"), registered claude ("max01"),
	// default codex (~/.codex), and unlinked codex ("codex2").
	for _, args := range [][]string{
		{"add", "codex", "work"},
		{"add", "agy", "google01"},
		{"add", "claude", "max01"},
	} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	codexProf, _ := st.Find("codex", "work")
	codexRoot, _ := a.s.ProfileRoot(codexProf)
	put(t, filepath.Join(codexRoot, "auth.json"), `{"tokens":{"id_token":"`+testJWT(t, `{"email":"work.user@company.com"}`)+`"}}`)

	agyProf, _ := st.Find("agy", "google01")
	agyRoot, _ := a.s.ProfileRoot(agyProf)
	put(t, filepath.Join(agyRoot, "antigravity-oauth-token"), `{"id_token_email":"agy.one@gmail.com"}`)

	claudeProf, _ := st.Find("claude", "max01")
	claudeRoot, _ := a.s.ProfileRoot(claudeProf)
	put(t, filepath.Join(claudeRoot, ".claude.json"), `{"oauthAccount":{"emailAddress":"claude.user@anthropic.example"}}`)

	defaultCodex := filepath.Join(a.home, ".codex")
	if err := os.MkdirAll(defaultCodex, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(defaultCodex, "auth.json"), `{"tokens":{"id_token":"`+testJWT(t, `{"email":"default.codex@gmail.com"}`)+`"}}`)

	extCodex := filepath.Join(a.home, ".codex-account-2")
	if err := os.MkdirAll(extCodex, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(extCodex, "auth.json"), `{"tokens":{"id_token":"`+testJWT(t, `{"email":"second.codex@gmail.com"}`)+`"}}`)
	put(t, filepath.Join(a.home, ".zshrc"), "alias codex2='CODEX_HOME=\"$HOME/.codex-account-2\" codex'\n")

	writeFakeCodexUsageScript(t, bin, map[string]string{
		codexRoot:                   `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":10,"windowDurationMins":300},"secondary":{"usedPercent":20,"windowDurationMins":10080}}}`,
		canonicalDir(defaultCodex):  `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":30,"windowDurationMins":300},"secondary":{"usedPercent":40,"windowDurationMins":10080}}}`,
		canonicalDir(extCodex):      `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":50,"windowDurationMins":300},"secondary":{"usedPercent":60,"windowDurationMins":10080}}}`,
	}, "")

	// 1. Check `ais` select menu shows all real emails without trailing spaces.
	out.Reset()
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	menuOut := out.String()
	for _, want := range []string{
		"agy.one@gmail.com",
		"work.user@company.com",
		"default.codex@gmail.com",
		"claude.user@anthropic.example",
	} {
		if !strings.Contains(menuOut, want) {
			t.Fatalf("select menu missing %q:\n%s", want, menuOut)
		}
	}
	for _, line := range strings.Split(menuOut, "\n") {
		if strings.HasSuffix(line, " ") && !strings.HasSuffix(line, ": ") {
			t.Fatalf("select menu has trailing space: %q", line)
		}
	}

	// 2. Check `ais ls` shows registered, Original CLI, and unlinked emails.
	out.Reset()
	if err := a.run(ctx, []string{"ls"}); err != nil {
		t.Fatal(err)
	}
	lsOut := out.String()
	for _, want := range []string{
		"agy.one@gmail.com",
		"work.user@company.com",
		"default.codex@gmail.com",
		"second.codex@gmail.com",
		"claude.user@anthropic.example",
	} {
		if !strings.Contains(lsOut, want) {
			t.Fatalf("ais ls missing %q:\n%s", want, lsOut)
		}
	}
	for _, line := range strings.Split(lsOut, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Fatalf("ais ls has trailing space: %q", line)
		}
	}

	// 3. Check `ais usage` shows actual logged-in accounts in headers within 82 columns.
	out.Reset()
	if err := a.run(ctx, []string{"usage"}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	usageOut := out.String()
	for _, want := range []string{
		"google01 *  ·  agy.one@gmail.com",
		"work *  ·  work.user@company.com",
		"Original CLI (unlinked)  ·  default.codex@gmail.com",
		"codex2 (unlinked)  ·  second.codex@gmail.com",
	} {
		if !strings.Contains(usageOut, want) {
			t.Fatalf("ais usage missing %q:\n%s", want, usageOut)
		}
	}
	for _, line := range strings.Split(usageOut, "\n") {
		if len([]rune(line)) > 82 {
			t.Fatalf("usage line wider than 82 cols: %q", line)
		}
	}

	// 4. Verify `ais doctor` remains redacted (no email leaked) and `state.json` stores no emails.
	// Note: writeFakeCodexUsageScript exits non-zero on `--version`, so `doctor` returns an error for codex version while still printing diagnostics.
	out.Reset()
	_ = a.run(ctx, []string{"doctor"})
	docOut := out.String()
	if !strings.Contains(docOut, "OK private state:") {
		t.Fatalf("doctor did not print diagnostics:\n%s", docOut)
	}
	for _, secret := range []string{"agy.one@gmail.com", "work.user@company.com", "second.codex@gmail.com", "claude.user@anthropic.example"} {
		if strings.Contains(docOut, secret) {
			t.Fatalf("doctor leaked email %q:\n%s", secret, docOut)
		}
	}
	stateRaw, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stateRaw), "@") {
		t.Fatalf("state.json must not persist emails: %s", stateRaw)
	}

	// 5. Verify usage header truncates extremely long emails cleanly.
	longHeader := usageAccountHeader("very-long-profile-name", strings.Repeat("a", 80)+"@example.com", true, false)
	if len([]rune(strings.TrimSuffix(longHeader, "\n"))) > 82 || !strings.Contains(longHeader, "…") {
		t.Fatalf("long usage header invalid: %q", longHeader)
	}
	_ = time.Now()
}
