package ais

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testApp(t *testing.T) (*app, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	home := t.TempDir()
	a := &app{s: testStore(t), home: home, in: strings.NewReader(""), out: out, errOut: out, env: []string{"HOME=" + home, "PATH=/bin"}}
	a.login = func(context.Context, adapter, string, []string) error { return nil }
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
	st, _ := a.s.read()
	old, _ := st.find("codex", "work")
	oldRoot, err := a.s.profileRoot(old)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(oldRoot, "auth.json"), "ORIGINAL-CREDENTIAL")
	if err := a.run(ctx, []string{"login", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, _ = a.s.read()
	fresh, _ := st.find("codex", "work")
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
	st, _ = a.s.read()
	if _, ok := st.find("codex", "work"); ok || st.Active["codex"] != "" {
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
	before, err := os.ReadFile(filepath.Join(a.s.root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.login = func(context.Context, adapter, string, []string) error { return errors.New("login cancelled") }
	if err := a.run(ctx, []string{"login", "claude", "max01"}); err == nil {
		t.Fatal("false login success")
	}
	after, err := os.ReadFile(filepath.Join(a.s.root, "state.json"))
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
	st, _ := a.s.read()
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
	st, err := a.s.read()
	if err != nil || len(st.Profiles) != 1 || st.Profiles[0].Provider != "codex" {
		t.Fatal("numeric add menu selected wrong provider", err)
	}
	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(context.Background(), []string{"add"}); err != nil {
		t.Fatal("q should cancel add menu", err)
	}
	st, err = a.s.read()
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
		return a.selectProfile(ctx, p.id, "default")
	}
	if err := a.run(context.Background(), []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.read()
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
		return a.remove(ctx, p.id, "work")
	}
	if err := a.run(ctx, []string{"login", "codex", "work"}); err == nil {
		t.Fatal("removed account resurrected")
	}
	st, err := a.s.read()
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
	st, _ := a.s.read()
	p, _ := st.find("codex", "work")
	root, err := a.s.profileRoot(p)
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
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	workBefore, _ := st.find("codex", "work")
	workRoot, err := a.s.profileRoot(workBefore)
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

	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("codex", "work"); ok {
		t.Fatal("old profile name still exists")
	}
	office, ok := st.find("codex", "office")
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
	root, err := a.s.inheritedRoot("codex", workRoot)
	if err != nil || root != workRoot {
		t.Fatalf("inheritedRoot failed after rename: %q, %v", root, err)
	}

	if err := a.run(ctx, []string{"mv", "codex", "personal", "home"}); err != nil {
		t.Fatal(err)
	}
	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("codex", "home"); !ok || st.Active["codex"] != "office" {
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
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("claude", "work_claude"); !ok {
		t.Fatalf("interactive rename failed: %+v", st.Profiles)
	}

	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"mv"}); err != nil {
		t.Fatalf("q should cancel interactive mv without error: %v", err)
	}
	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("claude", "work_claude"); !ok {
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
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.find("codex", "client_b")
	if !ok {
		t.Fatal("linked codex profile not saved")
	}
	root, err := a.s.profileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("linked codex profile copied auth.json into AIS")
	}
	resolved, linked, err := codexDataRoot(root, a.s.root)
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
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("codex", "codex3"); !ok {
		t.Fatalf("interactive link did not save codex3: %+v", st.Profiles)
	}
}
