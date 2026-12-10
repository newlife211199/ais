package ais

import (
	"bytes"
	"context"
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
