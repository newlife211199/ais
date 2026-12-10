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

func fixtureCLI(t *testing.T, id string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), id)
	script := `#!/bin/sh
if [ "$1" = --version ]; then
 case "$(basename "$0")" in codex) echo 'codex-cli 0.172.0';; *) echo '2.1.334 (Claude Code)';; esac
 exit 0
fi
case "$(basename "$0")" in
 codex) echo 'Logged in using ChatGPT' >&2;;
 claude) echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}';;
esac
`
	put(t, path, script)
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestNativeAuthenticationAndVersion(t *testing.T) {
	for _, id := range []string{"codex", "claude"} {
		t.Run(id, func(t *testing.T) {
			p, _ := adapterFor(id)
			path := fixtureCLI(t, id)
			if err := p.authenticate(context.Background(), path, os.Environ(), strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			put(t, path, "#!/bin/sh\necho '0.1.0'\n")
			if err := p.checkVersion(context.Background(), path); err == nil {
				t.Fatal("old version accepted")
			}
			put(t, path, "#!/bin/sh\nexit 12\n")
			if err := p.checkVersion(context.Background(), path); err == nil {
				t.Fatal("failed version accepted")
			}
			put(t, path, "#!/bin/sh\necho nope\n")
			if err := p.checkVersion(context.Background(), path); err == nil {
				t.Fatal("unrecognized version accepted")
			}
		})
	}
}
func TestDoctorAndListsAndInteractiveAccountCommands(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	codex := fixtureCLI(t, "codex")
	claude := fixtureCLI(t, "claude")
	a.env = append(a.env, "PATH="+filepath.Dir(codex)+string(os.PathListSeparator)+filepath.Dir(claude)+":/bin:/usr/bin")
	for _, args := range [][]string{{"ls"}, {"help"}, {"--version"}, {"doctor"}, {"add", "codex", "work"}, {"add", "claude", "max01"}, {"ls"}, {"doctor", "--auth"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(args, err)
		}
	}
	if !strings.Contains(out.String(), "native OAuth status authenticated") {
		t.Fatal("auth check absent")
	}
	a.reader = nil
	a.in = strings.NewReader("1\n")
	if err := a.run(ctx, []string{"login"}); err != nil {
		t.Fatal(err)
	}
	a.reader = nil
	a.in = strings.NewReader("1\n")
	if err := a.run(ctx, []string{"rm"}); err != nil {
		t.Fatal(err)
	}
	a.reader = nil
	a.in = strings.NewReader("2\nnewclaude\n")
	if err := a.run(ctx, []string{"add"}); err != nil {
		t.Fatal(err)
	}
	st, _ := a.s.read()
	p, _ := st.find("codex", "work")
	root, err := a.s.profileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "auth.json"), "fixture")
	if err := os.Chmod(filepath.Join(root, "auth.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"doctor"}); err == nil {
		t.Fatal("doctor accepted exposed credentials")
	}
}
func TestSettingsRejectMalformedAndProjectOverride(t *testing.T) {
	p, _ := adapterFor("claude")
	dir := t.TempDir()
	for _, body := range []string{`{`, `{"env":3}`} {
		put(t, filepath.Join(dir, "settings.json"), body)
		if err := p.checkSettings(dir); err == nil {
			t.Fatal("malformed settings accepted")
		}
	}
	if err := os.Remove(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	put(t, filepath.Join(project, ".claude", "settings.local.json"), `{"env":{"ANTHROPIC_AUTH_TOKEN":"SECRET"}}`)
	t.Chdir(project)
	if err := p.checkSettings(dir); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("project override was not safely refused")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }
func TestMenuOutputFailure(t *testing.T) {
	a, _ := testApp(t)
	a.out = brokenWriter{}
	a.errOut = brokenWriter{}
	if err := a.run(context.Background(), []string{"help"}); err == nil {
		t.Fatal("output failure ignored")
	}
	if _, err := a.choose(context.Background(), []string{"one"}); err == nil {
		t.Fatal("menu output failure ignored")
	}
}
func TestAtomicAndSnapshotFailureBoundaries(t *testing.T) {
	if _, err := openStore("relative"); err == nil {
		t.Fatal("relative state accepted")
	}
	if err := atomicWrite(filepath.Join(t.TempDir(), "missing", "file"), []byte("x")); err == nil {
		t.Fatal("invalid parent accepted")
	}
	src := filepath.Join(t.TempDir(), "large")
	put(t, src, "too big")
	budget := int64(1)
	if err := copyAsset(src, filepath.Join(t.TempDir(), "out"), map[string]bool{}, &budget, 0); err == nil {
		t.Fatal("snapshot budget bypassed")
	}
	if err := copyAsset(src, filepath.Join(t.TempDir(), "out"), map[string]bool{}, &budget, 65); err == nil {
		t.Fatal("depth limit bypassed")
	}
}

func TestDoctorFailsWhenRegisteredProviderDisappears(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"PATH=" + t.TempDir()}
	if err := a.run(ctx, []string{"doctor"}); err == nil {
		t.Fatal("doctor passed without installed provider for saved account")
	}
	if !strings.Contains(out.String(), "native CLI not found") {
		t.Fatal("missing actionable diagnostic")
	}
}
func TestMissingNativeExecReturnsError(t *testing.T) {
	if err := execNative(filepath.Join(t.TempDir(), "missing"), nil, os.Environ()); err == nil {
		t.Fatal("missing native executable accepted")
	}
}

func TestAgyAuthenticationUsesPrivateRoot(t *testing.T) {
	p, _ := adapterFor("agy")
	home := t.TempDir()
	root := filepath.Join(home, ".ais", "profiles", strings.Repeat("c", 32))
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(t.TempDir(), "agy")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$1" = acp ] && [ "$2" = --login ]; then
 case "$4" in --app-data-dir=../.ais/profiles/*) : ;; *) exit 90;; esac
 test "$AGY_CLI_FORCE_FILE_TOKEN_STORAGE" = 1 || exit 91
 printf fixture > "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token"; chmod 600 "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token";exit 0
fi
case "$1" in --app_data_dir=../.ais/profiles/*) : ;; *) exit 92;; esac
[ "$2" = models ] && [ -f "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token" ]
`
	put(t, native, script)
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	env, err := p.environment([]string{"HOME=" + home, "PATH=/bin"}, root)
	if err != nil {
		t.Fatal(err)
	}
	if p.loggedIn(context.Background(), native, env) {
		t.Fatal("empty root authenticated")
	}
	if err := p.authenticate(context.Background(), native, env, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !p.loggedIn(context.Background(), native, env) {
		t.Fatal("native private credential not recognized")
	}
}

func TestDoctorFailsForUnsupportedRegisteredProvider(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	native := fixtureCLI(t, "agy")
	a.env = []string{"PATH=" + filepath.Dir(native) + ":/bin:/usr/bin"}
	if err := a.s.update(ctx, func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: "google01", ID: strings.Repeat("a", 32)})
		st.Active["agy"] = "google01"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"doctor", "--auth"}); err == nil {
		t.Fatal("doctor certified unsupported registered provider")
	}
	if !strings.Contains(out.String(), "FAIL agy") {
		t.Fatal("missing unsupported profile diagnostic")
	}
}

func TestRemoveUnsupportedProfileRetainsCredentialsAndRepairsDoctor(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	native := fixtureCLI(t, "agy")
	a.env = []string{"PATH=" + filepath.Dir(native) + ":/bin:/usr/bin"}
	p := profile{Provider: "agy", Name: "google01", ID: strings.Repeat("b", 32)}
	retained := filepath.Join(a.s.root, "profiles", p.ID, "antigravity-oauth-token")
	put(t, retained, "FIXTURE-CREDENTIAL")
	if err := a.s.update(ctx, func(st *state) error {
		st.Profiles = append(st.Profiles, p)
		st.Active[p.Provider] = p.Name
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.login = func(context.Context, adapter, string, []string) error { t.Fatal("cleanup invoked login"); return nil }
	if err := a.run(ctx, []string{"rm", "agy", "google01"}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(retained); err != nil || string(data) != "FIXTURE-CREDENTIAL" {
		t.Fatal("cleanup changed retained credentials")
	}
	st, err := a.s.read()
	if err != nil || len(st.Profiles) != 0 || st.Active["agy"] != "" {
		t.Fatal("cleanup left unsupported selection")
	}
	if err := a.run(ctx, []string{"doctor"}); err != nil {
		t.Fatal(err)
	}
}
