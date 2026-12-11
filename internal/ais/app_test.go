package ais

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testApp(t *testing.T) (*app, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	home := t.TempDir()
	a := &app{s: testStore(t), home: home, in: strings.NewReader(""), out: out, errOut: out, env: []string{"HOME=" + home, "PATH=/bin"}}
	a.login = func(context.Context, adapter, string, []string) error { return nil }
	a.launch = func(context.Context, string, string) error { return nil }
	return a, out
}
func TestAccountLifecycleAndImmutableRelogin(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "codex", "personal"}, {"codex", "work"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := a.s.Read()
	old, _ := st.Find("codex", "work")
	oldRoot, err := a.s.ProfileRoot(old)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(oldRoot, "auth.json"), "ORIGINAL-CREDENTIAL")
	if err := a.run(ctx, []string{"login", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, _ = a.s.Read()
	fresh, _ := st.Find("codex", "work")
	if old.ID == fresh.ID {
		t.Fatal("relogin reused active directory")
	}
	b, err := os.ReadFile(filepath.Join(oldRoot, "auth.json"))
	if err != nil || string(b) != "ORIGINAL-CREDENTIAL" {
		t.Fatal("active auth changed")
	}
	if err := a.run(ctx, []string{"rm", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, _ = a.s.Read()
	if _, ok := st.Find("codex", "work"); ok || st.Active["codex"] != "" {
		t.Fatal("remove did not unregister")
	}
	if _, err := os.Stat(oldRoot); err != nil {
		t.Fatal("removed running session root")
	}
}
func TestFailedLoginPreservesState(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "claude", "max01"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.login = func(context.Context, adapter, string, []string) error { return errors.New("login cancelled") }
	if err := a.run(ctx, []string{"login", "claude", "max01"}); err == nil {
		t.Fatal("false login success")
	}
	after, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed login changed state")
	}
}
func TestMenuAndDefault(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	a.in = strings.NewReader("1\n")
	if err := a.run(ctx, []string{"codex"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "work") {
		t.Fatal("menu missing profile")
	}
	if err := a.run(ctx, []string{"codex", "default"}); err != nil {
		t.Fatal(err)
	}
	st, _ := a.s.Read()
	if st.Active["codex"] != "" {
		t.Fatal("default not restored")
	}
	a.in = strings.NewReader("")
	if err := a.run(ctx, nil); err == nil {
		t.Fatal("EOF must not select account")
	}
}

func TestAccountMenuGroupsProfilesAndListAlias(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "claude", "max01"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	a.in = strings.NewReader("1\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	menu := out.String()
	for _, want := range []string{"AIS  Select account", "CODEX", "CLAUDE CODE", "1  work", "active", "Original CLI", "Choose account"} {
		if !strings.Contains(menu, want) {
			t.Fatalf("menu missing %q: %s", want, menu)
		}
	}
	for _, line := range strings.Split(menu, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Fatal("menu has trailing spaces", line)
		}
	}
	if strings.Contains(menu, "1  codex / work") || strings.Contains(menu, "original CLI configuration") {
		t.Fatal("menu still repeats provider and verbose defaults")
	}
	out.Reset()
	if err := a.run(ctx, []string{"ls"}); err != nil {
		t.Fatal(err)
	}
	listed := out.String()
	if !strings.Contains(listed, "Accounts (2)") || !strings.Contains(listed, "CODEX") || !strings.Contains(listed, "Detected AI:") || strings.Contains(listed, "Installed AI detected") {
		t.Fatal("account list is not grouped")
	}
	out.Reset()
	if err := a.run(ctx, []string{"list"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != listed {
		t.Fatal("ais list differs from ais ls")
	}
	a.reader = nil
	a.in = strings.NewReader("q\n")
	out.Reset()
	if err := a.run(ctx, nil); err != nil {
		t.Fatal("q should cancel the menu without an error", err)
	}
	if !strings.HasSuffix(out.String(), "\n") {
		t.Fatal("cancelled menu should leave the next shell prompt on a new line")
	}
}

func TestMenuColorsAndPlainOutput(t *testing.T) {
	choices := []profile{{Provider: "agy", Name: "google01"}, {Provider: "codex", Name: "work"}, {Provider: "claude", Name: "max01"}}
	active := map[string]string{"agy": "google01", "codex": "work", "claude": "max01"}
	colored := menuView(choices, active, 0, true, "")
	for _, code := range []string{"\x1b[1;35m", "\x1b[1;36m", "\x1b[1;34m", "\x1b[1;32m", "\x1b[7m"} {
		if !strings.Contains(colored, code) {
			t.Fatalf("menu missing style %q", code)
		}
	}
	if strings.Contains(menuView(choices, active, 0, false, ""), "\x1b[") {
		t.Fatal("plain menu contains ANSI color codes")
	}
}

func TestAddMenuKeepsNumericInputAndCanCancel(t *testing.T) {
	a, _ := testApp(t)
	a.in = strings.NewReader("1\nwork\n")
	if err := a.run(context.Background(), []string{"add"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil || len(st.Profiles) != 1 || st.Profiles[0].Provider != "codex" {
		t.Fatal("numeric add menu selected wrong provider", err)
	}
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(context.Background(), []string{"add"}); err != nil {
		t.Fatal("q should cancel add menu", err)
	}
	st, err = a.s.Read()
	if err != nil || len(st.Profiles) != 1 {
		t.Fatal("cancelled add changed profiles", err)
	}
}
func TestInvalidAndUnsupportedCommands(t *testing.T) {
	a, _ := testApp(t)
	for _, args := range [][]string{{"codex", "missing"}, {"add", "codex", "../oops"}, {"add", "codex", "default"}, {"wat"}, {"ls", "extra"}, {"codex", "x", "extra"}} {
		if err := a.run(context.Background(), args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestConcurrentDefaultSelectionWinsOverPendingAdd(t *testing.T) {
	a, _ := testApp(t)
	a.login = func(ctx context.Context, p adapter, root string, env []string) error {
		return a.selectProfile(ctx, p.ID, "default")
	}
	if err := a.run(context.Background(), []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.Active["codex"] != "" {
		t.Fatal("pending add overwrote concurrent default selection")
	}
}

func TestConcurrentRemoveDuringLoginDoesNotResurrect(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	a.login = func(ctx context.Context, p adapter, root string, env []string) error {
		return a.remove(ctx, p.ID, "work")
	}
	if err := a.run(ctx, []string{"login", "codex", "work"}); err == nil {
		t.Fatal("removed account resurrected")
	}
	st, err := a.s.Read()
	if err != nil || len(st.Profiles) != 0 {
		t.Fatal("concurrent removal lost")
	}
}
func TestCustomRootAndDuplicateAdd(t *testing.T) {
	a, _ := testApp(t)
	custom := t.TempDir()
	put(t, filepath.Join(custom, "AGENTS.md"), "custom rules")
	a.env = append(a.env, "CODEX_HOME="+custom)
	if err := a.run(context.Background(), []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"add", "codex", "work"}); err == nil {
		t.Fatal("duplicate add accepted")
	}
	st, _ := a.s.Read()
	p, _ := st.Find("codex", "work")
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil || string(b) != "custom rules" {
		t.Fatal("custom config lost")
	}
	if err := a.run(context.Background(), []string{"login", "codex", "missing"}); err == nil {
		t.Fatal("relogin created missing profile")
	}
}

func TestRenameDirectActiveAndInactiveProfilesAndMvAlias(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "codex", "personal"}, {"codex", "work"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	workBefore, _ := st.Find("codex", "work")
	workRoot, err := a.s.ProfileRoot(workBefore)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(workRoot, "auth.json"), "KEEP-TOKEN")

	out.Reset()
	if err := a.run(ctx, []string{"rename", "codex", "work", "office"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Renamed codex / work to office.") {
		t.Fatalf("unexpected rename output: %q", out.String())
	}

	st, err = a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("codex", "work"); ok {
		t.Fatal("old profile name still exists")
	}
	office, ok := st.Find("codex", "office")
	if !ok || office.ID != workBefore.ID {
		t.Fatalf("renamed profile mismatch: %+v (want ID %s)", office, workBefore.ID)
	}
	if st.Active["codex"] != "office" {
		t.Fatalf("active profile = %q, want office", st.Active["codex"])
	}
	metaBytes, err := os.ReadFile(filepath.Join(workRoot, ".ais-profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta profile
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Name != "office" || meta.ID != workBefore.ID || meta.Provider != "codex" {
		t.Fatalf("unexpected .ais-profile.json metadata: %+v", meta)
	}
	if b, err := os.ReadFile(filepath.Join(workRoot, "auth.json")); err != nil || string(b) != "KEEP-TOKEN" {
		t.Fatal("credential file changed on rename")
	}
	root, err := a.s.InheritedRoot("codex", workRoot)
	if err != nil || root != workRoot {
		t.Fatalf("inheritedRoot failed after rename: %q, %v", root, err)
	}

	if err := a.run(ctx, []string{"mv", "codex", "personal", "home"}); err != nil {
		t.Fatal(err)
	}
	st, err = a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("codex", "home"); !ok || st.Active["codex"] != "office" {
		t.Fatalf("mv failed or overwrote active profile: %+v, active=%q", st.Profiles, st.Active["codex"])
	}
}

func TestRenameInteractiveAndCancel(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "claude", "max01"}); err != nil {
		t.Fatal(err)
	}
	a.in = strings.NewReader("1\nwork_claude\n")
	if err := a.run(ctx, []string{"rename"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("claude", "work_claude"); !ok {
		t.Fatalf("interactive rename failed: %+v", st.Profiles)
	}

	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"mv"}); err != nil {
		t.Fatalf("q should cancel interactive mv without error: %v", err)
	}
	st, err = a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("claude", "work_claude"); !ok {
		t.Fatal("cancelled mv altered state")
	}
}

func TestRenameValidationErrors(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "codex", "personal"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"rename", "codex"},
		{"rename", "codex", "work"},
		{"mv", "codex", "work", "a", "b"},
		{"rename", "unknown", "work", "office"},
		{"rename", "codex", "work", "default"},
		{"rename", "codex", "default", "office"},
		{"rename", "codex", "work", "../bad"},
		{"rename", "codex", "../bad", "office"},
		{"rename", "codex", "work", "work"},
		{"rename", "codex", "missing", "office"},
		{"rename", "codex", "work", "personal"},
	} {
		if err := a.run(ctx, args); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
}

func TestLinkExternalCodexAndCustomAgyUnderAnyName(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	put(t, filepath.Join(bin, "codex"), `#!/bin/sh
if [ "$1" = --version ]; then echo codex-cli 0.172.0; exit 0; fi
if [ "$1" = login ] && [ "$2" = status ]; then
  if [ -f "$CODEX_HOME/auth.json" ]; then echo "Logged in using ChatGPT"; exit 0; fi
  exit 1
fi
exit 1
`)
	if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
		t.Fatal(err)
	}
	extCodex := filepath.Join(a.home, ".codex-account-b")
	if err := os.MkdirAll(extCodex, 0755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(extCodex, "auth.json"), "FIXTURE-CODEX-SECRET")
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	a.login = func(context.Context, adapter, string, []string) error {
		t.Fatal("linking external codex account must not invoke OAuth")
		return nil
	}

	if err := a.run(ctx, []string{"add", "codex", "client_b", "--from", extCodex}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.Find("codex", "client_b")
	if !ok {
		t.Fatal("linked codex profile not saved")
	}
	root, err := a.s.ProfileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("linked codex profile copied auth.json into AIS")
	}
	resolved, linked, err := codexDataRoot(root, a.s.Root)
	if err != nil || !linked || resolved != canonicalDir(extCodex) {
		t.Fatalf("codexDataRoot = (%q, %v, %v), want %q", resolved, linked, err, canonicalDir(extCodex))
	}

	if err := a.run(ctx, []string{"rm", "codex", "client_b"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(extCodex, "auth.json")); err != nil || string(b) != "FIXTURE-CODEX-SECRET" {
		t.Fatal("rm modified external codex credential")
	}
}

func TestAddInteractiveLinksDiscoveredCodexAccount(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	put(t, filepath.Join(bin, "codex"), `#!/bin/sh
if [ "$1" = --version ]; then echo codex-cli 0.172.0; exit 0; fi
if [ "$1" = login ] && [ "$2" = status ]; then
  if [ -f "$CODEX_HOME/auth.json" ]; then echo "Logged in using ChatGPT"; exit 0; fi
  exit 1
fi
exit 1
`)
	if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
		t.Fatal(err)
	}
	extCodex := filepath.Join(a.home, ".codex-account-3")
	if err := os.MkdirAll(extCodex, 0755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(extCodex, "auth.json"), "FIXTURE-CODEX-3")
	put(t, filepath.Join(a.home, ".zshrc"), "alias codex3='CODEX_HOME=\"$HOME/.codex-account-3\" codex'\n")
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	a.login = func(context.Context, adapter, string, []string) error {
		t.Fatal("interactive link must not invoke OAuth")
		return nil
	}
	// 1 = codex, 1 = Link existing: codex3 (...), empty enter = accept suggested name "codex3"
	a.in = strings.NewReader("1\n1\n\n")
	if err := a.run(ctx, []string{"add"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("codex", "codex3"); !ok {
		t.Fatalf("interactive link did not save codex3: %+v", st.Profiles)
	}
}

func TestSelectMenuLaunchesChosenProfileAndDefault(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "claude", "max01"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	var launched []string
	a.launch = func(_ context.Context, provider, name string) error {
		launched = append(launched, provider+"/"+name)
		return nil
	}

	// Direct CLI selection switches active profile without launching.
	if err := a.run(ctx, []string{"codex", "work"}); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 0 {
		t.Fatalf("direct select should not launch, got %v", launched)
	}

	// Menu selection launches the chosen profile immediately.
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("3\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != "claude/max01" {
		t.Fatalf("menu launch = %v, want [claude/max01]", launched)
	}
	if !strings.Contains(out.String(), "Starting claude (max01)...") || strings.Contains(out.String(), "Run claude.") {
		t.Fatalf("unexpected menu launch output: %q", out.String())
	}

	// Selecting Original CLI in provider menu clears active and launches default.
	launched = nil
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("2\n")
	if err := a.run(ctx, []string{"codex"}); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != "codex/default" {
		t.Fatalf("default launch = %v, want [codex/default]", launched)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.Active["codex"] != "" {
		t.Fatalf("codex active = %q, want empty", st.Active["codex"])
	}

	// Cancelling the menu must not launch.
	launched = nil
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 0 {
		t.Fatalf("cancelled menu launched %v", launched)
	}

	// Launch errors propagate.
	a.launch = func(context.Context, string, string) error {
		return errors.New("launch failed")
	}
	a.reader = nil
	a.in = strings.NewReader("1\n")
	if err := a.run(ctx, []string{"codex"}); err == nil || !strings.Contains(err.Error(), "launch failed") {
		t.Fatalf("expected launch error, got %v", err)
	}
}

func TestMainMenuActionsEmptyStateAndShortcuts(t *testing.T) {
	// Verify empty-state rendering with ACTIONS and zero trailing spaces.
	emptyColored := accountMenuView(nil, mainMenuActions, map[string]string{}, 0, true, "", "u usage  a add  m manage")
	for _, want := range []string{"AIS  Select account", "No accounts yet.", "ACTIONS", "1  Check usage", "2  Add account", "3  Manage accounts", "u usage  a add  m manage"} {
		if !strings.Contains(emptyColored, want) {
			t.Fatalf("empty menu missing %q:\n%s", want, emptyColored)
		}
	}
	lines := strings.Split(emptyColored, "\n")
	for _, line := range lines[:len(lines)-1] {
		if strings.HasSuffix(line, " ") {
			t.Fatalf("empty menu line has trailing space: %q", line)
		}
	}
	if strings.Contains(accountMenuView(nil, mainMenuActions, map[string]string{}, 0, false, "", "u usage  a add  m manage"), "\x1b[") {
		t.Fatal("plain action menu contains ANSI escapes")
	}

	// Empty store: `ais` -> 'a' add codex/work -> 'b' back -> '1' select & launch codex/work.
	a, out := testApp(t)
	ctx := context.Background()
	var launched []string
	a.launch = func(_ context.Context, provider, name string) error {
		launched = append(launched, provider+"/"+name)
		return nil
	}
	a.in = strings.NewReader("a\n1\nwork\nb\n1\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != "codex/work" {
		t.Fatalf("launched after add = %v, want [codex/work]", launched)
	}

	// Usage hotkey 'u' -> refresh 'r' -> back 'b' -> quit 'q'.
	launched = nil
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("u\nr\nb\nq\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "AIS  USAGE") != 2 {
		t.Fatalf("expected 2 usage renders after refresh, got:\n%s", out.String())
	}
	if len(launched) != 0 {
		t.Fatalf("usage flow launched %v", launched)
	}

	// Numeric choice for Manage accounts (1=work, 2=Original CLI, 3=Check usage, 4=Add, 5=Manage)
	// -> 2 (Rename) -> 1 (work) -> office -> b (back) -> 1 (launch codex/office).
	launched = nil
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("5\n2\n1\noffice\nb\n1\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(launched) != 1 || launched[0] != "codex/office" {
		t.Fatalf("launched after rename = %v, want [codex/office]", launched)
	}

	// Manage -> cancel Add ('q') stays in Manage -> Doctor ('5') -> quit ('q').
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("m\n1\nq\n5\nq\n")
	if err := a.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "OK private state:") {
		t.Fatalf("expected doctor output, got:\n%s", out.String())
	}
}

func TestUnifiedInteractiveLoginSupportsReloginLinkAndNewAccount(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	put(t, filepath.Join(bin, "codex"), `#!/bin/sh
if [ "$1" = --version ]; then echo codex-cli 0.172.0; exit 0; fi
if [ "$1" = login ] && [ "$2" = status ]; then
  if [ -f "$CODEX_HOME/auth.json" ]; then echo "Logged in using ChatGPT"; exit 0; fi
  exit 1
fi
exit 1
`)
	if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
		t.Fatal(err)
	}
	extCodex := filepath.Join(a.home, ".codex-account-3")
	if err := os.MkdirAll(extCodex, 0755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(extCodex, "auth.json"), "FIXTURE-CODEX-3")
	put(t, filepath.Join(a.home, ".zshrc"), "alias codex3='CODEX_HOME=\"$HOME/.codex-account-3\" codex'\n")
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}

	// 1. Empty profiles: `ais login` still offers link + Sign in new account.
	// Options: 1=Link existing codex/codex3, 2=Sign in new account. Pick 2 -> 2 (claude) -> max01.
	a.in = strings.NewReader("2\n2\nmax01\n")
	if err := a.run(ctx, []string{"login"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "AIS  Login / Add account") || !strings.Contains(out.String(), "Sign in new account (official OAuth)") {
		t.Fatalf("unified login menu missing header or new option:\n%s", out.String())
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	maxBefore, ok := st.Find("claude", "max01")
	if !ok {
		t.Fatalf("expected claude/max01 from ais login, got %+v", st.Profiles)
	}

	// 2. With 1 registered + 1 unlinked: options are 1=Re-login claude/max01, 2=Link existing codex/codex3, 3=Sign in new.
	// Pick 2 (Link existing) -> accept default name "codex3". Must NOT invoke OAuth.
	a.login = func(context.Context, adapter, string, []string) error {
		t.Fatal("linking existing account from ais login must not invoke OAuth")
		return nil
	}
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("2\n\n")
	if err := a.run(ctx, []string{"login"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Re-login: claude / max01") || !strings.Contains(out.String(), "Link existing: codex / codex3") {
		t.Fatalf("unified login missing re-login or link option:\n%s", out.String())
	}
	st, err = a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Find("codex", "codex3"); !ok {
		t.Fatalf("expected codex/codex3 linked via ais login: %+v", st.Profiles)
	}

	// 3. Pick 2 (Re-login claude/max01, ordered after codex/codex3) -> rotates profile ID.
	a.login = func(context.Context, adapter, string, []string) error { return nil }
	a.reader = nil
	a.in = strings.NewReader("2\n")
	if err := a.run(ctx, []string{"login"}); err != nil {
		t.Fatal(err)
	}
	st, err = a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	maxAfter, ok := st.Find("claude", "max01")
	if !ok || maxAfter.ID == maxBefore.ID {
		t.Fatalf("re-login did not rotate profile ID: before=%s after=%+v", maxBefore.ID, maxAfter)
	}

	// 4. Verify `ais ls` reflects registered profiles, Original CLI, and unlinked accounts consistently.
	extCodex2 := filepath.Join(a.home, ".codex-account-b")
	if err := os.MkdirAll(extCodex2, 0755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(extCodex2, "auth.json"), "FIXTURE-CODEX-B")
	out.Reset()
	if err := a.run(ctx, []string{"ls"}); err != nil {
		t.Fatal(err)
	}
	listed := out.String()
	for _, want := range []string{"Accounts (2)", "1 unlinked", "CODEX", "codex3", "Original CLI", "codex-account-b", "unlinked", "CLAUDE CODE", "max01"} {
		if !strings.Contains(listed, want) {
			t.Fatalf("ais ls missing %q:\n%s", want, listed)
		}
	}

	// 5. Cancel with q leaves state unchanged.
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"login"}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveListsAndLogsOutOriginalCLIAccounts(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	logDir := t.TempDir()

	put(t, filepath.Join(bin, "codex"), `#!/bin/sh
if [ "$1" = logout ]; then
  if [ -n "$FAIL_LOGOUT" ]; then exit 1; fi
  printf "%s\n" "${CODEX_HOME:-UNSET}" > "`+logDir+`/codex-logout-env"
  exit 0
fi
exit 1
`)
	put(t, filepath.Join(bin, "claude"), `#!/bin/sh
if [ "$1" = auth ] && [ "$2" = logout ]; then
  printf "%s\n" "${CLAUDE_CONFIG_DIR:-UNSET}" > "`+logDir+`/claude-logout-env"
  exit 0
fi
exit 1
`)
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = logout ]; then
  printf "%s|%s\n" "${AIS_AGY_PROFILE_ROOT:-UNSET}" "${AGY_CLI_FORCE_FILE_TOKEN_STORAGE:-UNSET}" > "`+logDir+`/agy-logout-env"
  exit 0
fi
exit 1
`)
	for _, name := range []string{"codex", "claude", "agy"} {
		if err := os.Chmod(filepath.Join(bin, name), 0700); err != nil {
			t.Fatal(err)
		}
	}

	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"add", "claude", "max01"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	workProf, _ := st.Find("codex", "work")
	workRoot, err := a.s.ProfileRoot(workProf)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(workRoot, "auth.json"), `{"email":"work@example.com"}`)

	// Create Original CLI credentials in default locations.
	codexDefaultAuth := filepath.Join(a.home, ".codex", "auth.json")
	put(t, codexDefaultAuth, `{"email":"orig-codex@example.com"}`)
	claudeDefaultCred := filepath.Join(a.home, ".claude", ".credentials.json")
	put(t, claudeDefaultCred, "FIXTURE-CLAUDE-CRED")
	put(t, filepath.Join(a.home, ".claude.json"), `{"oauthAccount":{"emailAddress":"orig-claude@example.com"}}`)

	agyDefaultToken := filepath.Join(a.home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if runtime.GOOS == "darwin" {
		put(t, agyDefaultToken, `{"id_token_email":"orig-agy@example.com"}`)
	}

	// Simulate inherited managed CODEX_HOME to verify default logout strips it.
	a.env = []string{
		"HOME=" + a.home,
		"PATH=" + bin + ":/bin:/usr/bin",
		"CODEX_HOME=" + workRoot,
	}

	// Interactive `ais rm` lists registered profiles and Original CLI entries; cancel first to inspect menu.
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"rm"}); err != nil {
		t.Fatal(err)
	}
	menu := out.String()
	wantEntries := []string{
		"AIS  Remove account",
		"codex / work · work@example.com",
		"codex / Original CLI · orig-codex@example.com (logout native)",
		"claude / max01",
		"claude / Original CLI · orig-claude@example.com (logout native)",
	}
	if runtime.GOOS == "darwin" {
		wantEntries = append(wantEntries, "agy / Original CLI · orig-agy@example.com (logout native)")
	}
	for _, want := range wantEntries {
		if !strings.Contains(menu, want) {
			t.Fatalf("remove menu missing %q:\n%s", want, menu)
		}
	}

	// Failed logout must keep default credential file intact.
	a.env = append(a.env, "FAIL_LOGOUT=1")
	if err := a.run(ctx, []string{"rm", "codex", "default"}); err == nil {
		t.Fatal("expected error when native logout fails")
	}
	if _, err := os.Stat(codexDefaultAuth); err != nil {
		t.Fatalf("failed logout removed default codex auth: %v", err)
	}

	// Select codex / Original CLI interactively (index 2 on non-darwin, 3 on darwin).
	a.env = []string{
		"HOME=" + a.home,
		"PATH=" + bin + ":/bin:/usr/bin",
		"CODEX_HOME=" + workRoot,
	}
	codexDefaultIdx := "2\n"
	if runtime.GOOS == "darwin" {
		codexDefaultIdx = "3\n"
	}
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader(codexDefaultIdx)
	if err := a.run(ctx, []string{"rm"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Logged out Original CLI for codex") {
		t.Fatalf("unexpected remove output: %q", out.String())
	}
	if _, err := os.Stat(codexDefaultAuth); !os.IsNotExist(err) {
		t.Fatalf("default codex auth still exists after logout: %v", err)
	}
	if envData, err := os.ReadFile(filepath.Join(logDir, "codex-logout-env")); err != nil || strings.TrimSpace(string(envData)) != "UNSET" {
		t.Fatalf("codex logout inherited CODEX_HOME=%q, want UNSET", string(envData))
	}
	if _, err := os.Stat(filepath.Join(workRoot, "auth.json")); err != nil {
		t.Fatalf("logging out Original CLI touched registered work profile: %v", err)
	}

	// After logout, codex / Original CLI is no longer listed in Remove account.
	out.Reset()
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"rm"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "codex / Original CLI") {
		t.Fatalf("logged-out codex Original CLI still listed:\n%s", out.String())
	}

	// Direct `ais rm claude default` logs out Claude default and clears .credentials.json.
	if err := a.run(ctx, []string{"rm", "claude", "default"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(claudeDefaultCred); !os.IsNotExist(err) {
		t.Fatalf("default claude .credentials.json still exists: %v", err)
	}

	if runtime.GOOS == "darwin" {
		if err := a.run(ctx, []string{"rm", "agy", "default"}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(agyDefaultToken); !os.IsNotExist(err) {
			t.Fatalf("default agy token still exists: %v", err)
		}
	}
}


func TestGCCommandDryRunYesLogoutAndJSON(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	profilesDir := filepath.Join(a.s.Root, "profiles")
	if err := privateDir(profilesDir); err != nil {
		t.Fatal(err)
	}
	retainedID := strings.Repeat("f", 32)
	retainedDir := filepath.Join(profilesDir, retainedID)
	if err := privateDir(retainedDir); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(retainedDir, ".ais-profile.json"), `{"provider":"codex","name":"stale","id":"`+retainedID+`"}`)
	put(t, filepath.Join(retainedDir, "auth.json"), "123456")

	if err := a.run(ctx, []string{"gc", "--bad"}); err == nil {
		t.Fatal("expected unknown flag error")
	}

	out.Reset()
	if err := a.run(ctx, []string{"gc"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), retainedID) || !strings.Contains(out.String(), "ais gc --yes") {
		t.Fatalf("unexpected dry-run output: %s", out.String())
	}
	if _, err := os.Stat(retainedDir); err != nil {
		t.Fatalf("dry-run deleted directory: %v", err)
	}

	out.Reset()
	if err := a.run(ctx, []string{"gc", "--yes", "--json"}); err != nil {
		t.Fatal(err)
	}
	var rep struct {
		DryRun       bool `json:"dryRun"`
		DeletedCount int  `json:"deletedCount"`
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid gc json %q: %v", out.String(), err)
	}
	if rep.DryRun || rep.DeletedCount != 1 {
		t.Fatalf("unexpected gc json report: %+v", rep)
	}
	if _, err := os.Stat(retainedDir); !os.IsNotExist(err) {
		t.Fatalf("gc --yes did not delete directory: %v", err)
	}
}


func TestListDoctorAndCurrentJSON(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := a.run(ctx, []string{"ls", "--json"}); err != nil {
		t.Fatal(err)
	}
	var lsOut struct {
		RegisteredCount int               `json:"registeredCount"`
		Active          map[string]string `json:"active"`
	}
	if err := json.Unmarshal(out.Bytes(), &lsOut); err != nil {
		t.Fatalf("invalid ls json %q: %v", out.String(), err)
	}
	if lsOut.RegisteredCount != 1 || lsOut.Active["codex"] != "work" {
		t.Fatalf("unexpected ls json: %+v", lsOut)
	}

	out.Reset()
	if err := a.run(ctx, []string{"current", "codex"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "work" {
		t.Fatalf("unexpected current codex: %q", out.String())
	}

	out.Reset()
	if err := a.run(ctx, []string{"current", "--json"}); err != nil {
		t.Fatal(err)
	}
	var curMap map[string]string
	if err := json.Unmarshal(out.Bytes(), &curMap); err != nil {
		t.Fatalf("invalid current json %q: %v", out.String(), err)
	}
	if curMap["codex"] != "work" || curMap["claude"] != "default" || curMap["agy"] != "default" {
		t.Fatalf("unexpected current map: %+v", curMap)
	}

	out.Reset()
	_ = a.run(ctx, []string{"doctor", "--json"})
	var docRep struct {
		StateRoot string `json:"stateRoot"`
	}
	if err := json.Unmarshal(out.Bytes(), &docRep); err != nil {
		t.Fatalf("invalid doctor json %q: %v", out.String(), err)
	}
	if docRep.StateRoot != a.s.Root {
		t.Fatalf("unexpected doctor stateRoot: %+v", docRep)
	}
}


func TestCompletionScriptsAndDynamicProfileHelper(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := a.run(ctx, []string{"completion", "zsh"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "#compdef ais") || !strings.Contains(out.String(), "__complete") {
		t.Fatalf("unexpected zsh completion output: %s", out.String())
	}

	out.Reset()
	if err := a.run(ctx, []string{"completion", "bash"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "complete -F _ais_completions ais") || !strings.Contains(out.String(), "__complete") {
		t.Fatalf("unexpected bash completion output: %s", out.String())
	}

	if err := a.run(ctx, []string{"completion", "fish"}); err == nil {
		t.Fatal("expected error for unsupported shell")
	}

	out.Reset()
	if err := a.run(ctx, []string{"__complete", "codex"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != 2 || got[0] != "work" || got[1] != "default" {
		t.Fatalf("unexpected __complete output: %#v", got)
	}
}


func TestSelectBestProfileCLI(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$2" = usage ] && [ "$3" = --json ]; then
  if grep -q "HIGH" "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token"; then
    echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"5h","window":"5h","remaining_fraction":0.92},{"name":"Weekly","window":"weekly","remaining_fraction":0.85}]}]}}}'
  else
    echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"5h","window":"5h","remaining_fraction":0.15},{"name":"Weekly","window":"weekly","remaining_fraction":0.95}]}]}}}'
  fi
  exit 0
fi
exit 0
`)
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}

	for i, spec := range []struct {
		name  string
		token string
	}{
		{"low", "LOW"},
		{"high", "HIGH"},
	} {
		id := strings.Repeat(string(rune('a'+i)), 32)
		if err := a.s.Update(ctx, func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: spec.name, ID: id})
			if i == 0 {
				st.Active["agy"] = spec.name
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.Root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, "antigravity-oauth-token"), spec.token)
	}

	if err := a.run(ctx, []string{"opencode", "--best"}); err == nil {
		t.Fatal("expected error for opencode --best")
	}

	// Verify claude --best selects the Claude profile with higher remaining quota.
	for i, spec := range []struct {
		name string
		used int
	}{
		{"claude_low", 85},
		{"claude_high", 15},
	} {
		id := strings.Repeat(string(rune('d'+i)), 32)
		if err := a.s.Update(ctx, func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "claude", Name: spec.name, ID: id})
			if i == 0 {
				st.Active["claude"] = spec.name
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.Root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		a.env = []string{"HOME=" + a.home, "AIS_HOME=" + a.s.Root, "CLAUDE_CONFIG_DIR=" + root, "PATH=" + bin + ":/bin:/usr/bin"}
		a.in = strings.NewReader(`{"rate_limits":{"five_hour":{"used_percentage":` + strings.TrimSpace(string([]byte{byte('0'+spec.used/10), byte('0'+spec.used%10)})) + `},"seven_day":{"used_percentage":` + strings.TrimSpace(string([]byte{byte('0'+spec.used/10), byte('0'+spec.used%10)})) + `}}}`)
		if err := a.run(ctx, []string{"__claude-statusline"}); err != nil {
			t.Fatal(err)
		}
	}
	a.env = []string{"HOME=" + a.home, "AIS_HOME=" + a.s.Root, "PATH=" + bin + ":/bin:/usr/bin"}
	out.Reset()
	if err := a.run(ctx, []string{"claude", "--best"}); err != nil {
		t.Fatalf("claude --best failed: %v", err)
	}
	if !strings.Contains(out.String(), "Selected claude_high") {
		t.Fatalf("expected claude_high to be selected, got: %s", out.String())
	}

	out.Reset()
	if err := a.run(ctx, []string{"agy", "--best"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Selected high") {
		t.Fatalf("expected high to be selected, got: %s", out.String())
	}
	st, err := a.s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.Active["agy"] != "high" {
		t.Fatalf("expected active agy=high, got %q", st.Active["agy"])
	}
}


func TestRunEnvPinUnpinAndCurrentWithAISRC(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "global_p"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"add", "codex", "proj_p"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"codex", "global_p"}); err != nil {
		t.Fatal(err)
	}

	proj := filepath.Join(a.home, "workspace", "app")
	if err := os.MkdirAll(proj, 0700); err != nil {
		t.Fatal(err)
	}
	a.cwd = proj

	// Test ais run passes provider, profile, and args without changing state.json.
	var gotProv, gotProf string
	var gotArgs []string
	a.runExec = func(_ context.Context, provider, profileName string, passArgs []string) error {
		gotProv = provider
		gotProf = profileName
		gotArgs = passArgs
		return nil
	}
	before, _ := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err := a.run(ctx, []string{"run", "codex", "proj_p", "--", "--model", "gpt-5"}); err != nil {
		t.Fatal(err)
	}
	if gotProv != "codex" || gotProf != "proj_p" || len(gotArgs) != 2 || gotArgs[0] != "--model" || gotArgs[1] != "gpt-5" {
		t.Fatalf("unexpected runExec invocation: %q %q %#v", gotProv, gotProf, gotArgs)
	}
	after, _ := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if string(before) != string(after) {
		t.Fatal("ais run mutated state.json")
	}

	// Test ais pin, ais current, and ais env.
	out.Reset()
	if err := a.run(ctx, []string{"pin", "codex", "proj_p"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := a.run(ctx, []string{"current", "codex"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "proj_p" {
		t.Fatalf("expected current codex to reflect .aisrc proj_p, got %q", out.String())
	}
	out.Reset()
	if err := a.run(ctx, []string{"current", "codex", "--json"}); err != nil {
		t.Fatal(err)
	}
	var curObj struct {
		Provider string `json:"provider"`
		Active   string `json:"active"`
		Source   string `json:"source"`
	}
	if err := json.Unmarshal(out.Bytes(), &curObj); err != nil {
		t.Fatal(err)
	}
	if curObj.Active != "proj_p" || curObj.Source != ".aisrc" {
		t.Fatalf("unexpected current --json with .aisrc: %+v", curObj)
	}

	out.Reset()
	if err := a.run(ctx, []string{"env", "codex"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "export CODEX_HOME=") {
		t.Fatalf("unexpected ais env output: %q", out.String())
	}

	out.Reset()
	if err := a.run(ctx, []string{"env", "codex", "default", "--json"}); err != nil {
		t.Fatal(err)
	}
	var envJSON struct {
		Profile string   `json:"profile"`
		Unsets  []string `json:"unsets"`
	}
	if err := json.Unmarshal(out.Bytes(), &envJSON); err != nil {
		t.Fatal(err)
	}
	if envJSON.Profile != "default" || len(envJSON.Unsets) == 0 || envJSON.Unsets[0] != "CODEX_HOME" {
		t.Fatalf("unexpected env --json output: %+v", envJSON)
	}

	if err := a.run(ctx, []string{"unpin", "codex"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := a.run(ctx, []string{"current", "codex"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "global_p" {
		t.Fatalf("expected fallback to global_p after unpin, got %q", out.String())
	}
}


func TestSyncCommandCLIFlagsDryRunForceAndJSON(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	defaultCodex := filepath.Join(a.home, ".codex")
	if err := privateDir(filepath.Join(defaultCodex, "skills", "clean")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(defaultCodex, "config.toml"), "model = \"gpt-5\"\n")
	put(t, filepath.Join(defaultCodex, "skills", "clean", "SKILL.md"), "doc")

	out.Reset()
	if err := a.run(ctx, []string{"sync", "codex", "work", "--dry-run", "--json"}); err != nil {
		t.Fatal(err)
	}
	var dry struct {
		DryRun  bool `json:"dryRun"`
		Results []struct {
			Target string   `json:"target"`
			Copied []string `json:"copied"`
		} `json:"results"`
	}
	if err := json.Unmarshal(out.Bytes(), &dry); err != nil {
		t.Fatal(err)
	}
	if !dry.DryRun || len(dry.Results) != 1 || len(dry.Results[0].Copied) != 2 {
		t.Fatalf("unexpected sync dry-run json: %+v", dry)
	}

	out.Reset()
	if err := a.run(ctx, []string{"sync", "codex", "--all", "--only", "skills"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "work") || !strings.Contains(out.String(), "1 copied") {
		t.Fatalf("unexpected sync output: %s", out.String())
	}
}
