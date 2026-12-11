package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollectExternalProvidersExcludesCoreAndGroupsInstalls(t *testing.T) {
	home := t.TempDir()
	cursorDir := filepath.Join(home, ".cursor")
	if err := os.MkdirAll(cursorDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cursorDir, "cli-config.json"), []byte(`{"model":{"modelId":"claude-sonnet-5","displayNameShort":"Claude Sonnet 5"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ocDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(ocDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ocDir, "opencode.json"), []byte(`{"model":"anthropic/claude-sonnet-4","provider":{"anthropic":{"apiKey":"SECRET-IGNORED"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	geminiDir := filepath.Join(home, ".gemini")
	if err := os.MkdirAll(geminiDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geminiDir, "google_accounts.json"), []byte(`{"active":"dev@example.com"}`), 0600); err != nil {
		t.Fatal(err)
	}
	manifestDir := filepath.Join(home, ".ollama", "models", "manifests", "registry.ollama.ai", "library", "llama3")
	if err := os.MkdirAll(manifestDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manifestDir, "latest"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}

	installed := []DiscoveredAI{
		{Name: "Antigravity IDE.app", Kind: "app", Path: "/Applications/Antigravity IDE.app"},
		{Name: "Antigravity.app", Kind: "app", Path: "/Applications/Antigravity.app"},
		{Name: "ChatGPT.app", Kind: "app", Path: "/Applications/ChatGPT.app"},
		{Name: "Claude.app", Kind: "app", Path: "/Applications/Claude.app"},
		{Name: "Cursor.app", Kind: "app", Path: "/Applications/Cursor.app"},
		{Name: "agy", Kind: "cli", Path: "/usr/local/bin/agy"},
		{Name: "agy2", Kind: "cli", Path: "/usr/local/bin/agy2", Linkable: true},
		{Name: "agy7", Kind: "cli", Path: "/usr/local/bin/agy7"},
		{Name: "codex", Kind: "cli", Path: "/usr/local/bin/codex"},
		{Name: "claude", Kind: "cli", Path: "/usr/local/bin/claude"},
		{Name: "cursor", Kind: "cli", Path: "/usr/local/bin/cursor"},
		{Name: "cursor-agent", Kind: "cli", Path: "/usr/local/bin/cursor-agent"},
		{Name: "opencode", Kind: "cli", Path: "/usr/local/bin/opencode"},
		{Name: "gemini", Kind: "cli", Path: "/usr/local/bin/gemini"},
		{Name: "ollama", Kind: "cli", Path: "/usr/local/bin/ollama"},
		{Name: "copilot", Kind: "cli", Path: "/usr/local/bin/copilot"},
	}

	got := CollectExternalProviders(home, []string{"HOME=" + home}, installed)
	if len(got) != 3 {
		t.Fatalf("expected 3 grouped external providers (gemini, copilot, ollama) with opencode & cursor promoted to main tabs, got %d: %#v", len(got), got)
	}
	byID := map[string]ExternalProviderInfo{}
	for _, p := range got {
		byID[p.ID] = p
		if strings.Contains(p.Summary+p.ActiveModel+p.Account, "SECRET-IGNORED") {
			t.Fatalf("leaked secret into provider metadata: %#v", p)
		}
	}
	if _, hasOC := byID["opencode"]; hasOC {
		t.Fatalf("opencode should be excluded from Other external tab now that it is core-managed")
	}
	if _, hasCur := byID["cursor"]; hasCur {
		t.Fatalf("cursor should be excluded from Other external tab now that it has its own tab")
	}
	curInfo := CollectNamedProviderInfo(home, []string{"HOME=" + home}, installed, "cursor")
	if curInfo == nil || len(curInfo.Installations) != 3 || curInfo.ActiveModel != "Claude Sonnet 5" {
		t.Fatalf("unexpected cursor grouping/model: %#v", curInfo)
	}
	if byID["gemini"].Account != "dev@example.com" {
		t.Fatalf("unexpected gemini account: %#v", byID["gemini"])
	}
	if !strings.Contains(byID["ollama"].ActiveModel, "1 local model") {
		t.Fatalf("unexpected ollama metadata: %#v", byID["ollama"])
	}
	if _, hasCopilot := byID["copilot"]; !hasCopilot {
		t.Fatalf("expected copilot in grouped external providers")
	}
}

func TestInspectExternalAndOpenCodeAdapterIsolation(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	ocScript := `#!/bin/sh
if [ "$1" = --version ]; then echo 'opencode v2.0.24'; exit 0; fi
data_home="${XDG_DATA_HOME:-$HOME/.local/share}"
if [ "$1" = auth ] && [ "$2" = list ]; then
  mkdir -p "$data_home/opencode"
  if [ -f "$data_home/opencode/connected" ]; then
    printf '[{"provider":"github-copilot","label":"work","token":"SECRET-TOKEN"}]\n'
  else
    printf '[]\n'
  fi
  exit 0
fi
if [ "$1" = auth ] && [ "$2" = login ]; then
  mkdir -p "$data_home/opencode"
  touch "$data_home/opencode/connected"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte(ocScript), 0700); err != nil {
		t.Fatal(err)
	}
	cursorScript := `#!/bin/sh
if [ "$1" = status ]; then
  printf '{"status":"authenticated","isAuthenticated":true,"userInfo":{"email":"cursor@example.com"}}\n'
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "cursor-agent"), []byte(cursorScript), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}

	// Seed source ~/.config/opencode/opencode.json + verify XDG isolation in core.Service.
	srcCfg := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(srcCfg, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcCfg, "opencode.json"), []byte(`{"model":"anthropic/claude-sonnet-4"}`), 0600); err != nil {
		t.Fatal(err)
	}
	aisRoot := filepath.Join(home, ".ais")
	store, err := OpenStore(aisRoot)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, home, env, "", func(c context.Context, ad Adapter, root string, pEnv []string) error {
		native, err := FindNative(ad.ID, EnvValue(pEnv, "PATH"), "")
		if err != nil {
			return err
		}
		return ad.Authenticate(c, native, pEnv, strings.NewReader(""), os.Stdout, os.Stderr)
	})
	p, err := AdapterFor("opencode")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOrLogin(context.Background(), p, "oc-work", false, "", nil); err != nil {
		t.Fatal(err)
	}
	profEnv, err := svc.ResolveProfileEnv("opencode", "oc-work")
	if err != nil {
		t.Fatal(err)
	}
	names, err := InspectOpenCodeEnvAuth(context.Background(), profEnv, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "github-copilot (work)" {
		t.Fatalf("unexpected isolated opencode auth list: %#v", names)
	}
	// Default environment remains isolated from oc-work login.
	defEnv, err := svc.ResolveProfileEnv("opencode", "default")
	if err != nil {
		t.Fatal(err)
	}
	if adNames, err := InspectOpenCodeEnvAuth(context.Background(), defEnv, ""); err != nil || len(adNames) != 0 {
		t.Fatalf("default opencode env leaked oc-work credentials: names=%v err=%v", adNames, err)
	}
	// Seeded opencode.json lives under profile XDG_CONFIG_HOME/opencode.json and is editable via Get/SaveExternalProviderConfig.
	cfg, err := GetExternalProviderConfig(home, profEnv, "opencode")
	if err != nil || cfg.Model != "anthropic/claude-sonnet-4" {
		t.Fatalf("expected seeded profile opencode.json, got %#v err=%v", cfg, err)
	}

	cur, err := InspectExternalProvider(context.Background(), home, env, "", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if cur.Account != "cursor@example.com" {
		t.Fatalf("unexpected cursor inspect result: %#v", cur)
	}

	// Verify cursor-agent about --format json populates account, subscription tier, and model quickly.
	cursorAbout := `#!/bin/sh
if [ "$1" = about ]; then
  printf '{"userEmail":"pro@example.com","subscriptionTier":"Pro","model":"Claude Sonnet 5"}\n'
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "cursor-agent"), []byte(cursorAbout), 0700); err != nil {
		t.Fatal(err)
	}
	curAbout, err := InspectExternalProvider(context.Background(), home, env, "", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if curAbout.Account != "pro@example.com" || curAbout.ActiveModel != "Pro · Claude Sonnet 5" {
		t.Fatalf("unexpected cursor about inspect result: %#v", curAbout)
	}

	if _, err := InspectExternalProvider(context.Background(), home, env, "", "unknown-evil"); err == nil {
		t.Fatal("accepted unknown external provider ID")
	}
}

func TestRunBoundedExternalKillsProcessGroupOnTimeout(t *testing.T) {
	bin := t.TempDir()
	script := filepath.Join(bin, "hang")
	// Spawn a background child holding stdout open to ensure process-group kill prevents Wait() blocking.
	if err := os.WriteFile(script, []byte("#!/bin/sh\n(sleep 30) &\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, timedOut, err := runBoundedExternal(context.Background(), 200*time.Millisecond, script, nil, nil)
	elapsed := time.Since(start)
	if !timedOut || err == nil {
		t.Fatalf("expected timeout, got timedOut=%v err=%v", timedOut, err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("runBoundedExternal blocked too long on child process group: %v", elapsed)
	}
}

func TestExternalProviderConfigGetAndSavePreservesUnknownFields(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "PATH=/bin:/usr/bin"}

	// Setup Cursor config with extra fields that must be preserved across saves.
	cursorDir := filepath.Join(home, ".cursor")
	if err := os.MkdirAll(cursorDir, 0700); err != nil {
		t.Fatal(err)
	}
	cursorFile := filepath.Join(cursorDir, "cli-config.json")
	if err := os.WriteFile(cursorFile, []byte(`{"permissions":{"allow":["Shell(ls)"]},"authInfo":{"email":"c@example.com"},"display":{"mode":"zen","showLineNumbers":false},"editor":{"vimMode":false},"model":{"modelId":"claude-sonnet-5","displayNameShort":"Claude Sonnet 5"}}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Setup OpenCode config with MCP section preserved.
	ocDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(ocDir, 0700); err != nil {
		t.Fatal(err)
	}
	ocFile := filepath.Join(ocDir, "opencode.json")
	if err := os.WriteFile(ocFile, []byte(`{"mcp":{"pencil":{"enabled":true}}}`), 0600); err != nil {
		t.Fatal(err)
	}

	curCfg, err := GetExternalProviderConfig(home, env, "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if curCfg.Model != "claude-sonnet-5" || curCfg.Mode != "zen" || curCfg.VimMode {
		t.Fatalf("unexpected initial cursor config: %#v", curCfg)
	}
	curCfg.Model = "gpt-5"
	curCfg.VimMode = true
	curCfg.ShowLineNumbers = true
	curInfo, err := SaveExternalProviderConfig(home, env, "", curCfg)
	if err != nil {
		t.Fatal(err)
	}
	if curInfo.Account != "c@example.com" || curInfo.ActiveModel != "gpt-5" {
		t.Fatalf("unexpected updated cursor info: %#v", curInfo)
	}
	curRaw, err := os.ReadFile(cursorFile)
	if err != nil || !strings.Contains(string(curRaw), "Shell(ls)") || !strings.Contains(string(curRaw), `"vimMode": true`) {
		t.Fatalf("cursor save dropped or failed to persist fields: %s (%v)", curRaw, err)
	}

	ocCfg, err := GetExternalProviderConfig(home, env, "opencode")
	if err != nil {
		t.Fatal(err)
	}
	ocCfg.Model = "openai/gpt-5"
	ocCfg.SmallModel = "openai/gpt-5-mini"
	ocCfg.Share = "manual"
	ocCfg.Autoupdate = false
	ocInfo, err := SaveExternalProviderConfig(home, env, "", ocCfg)
	if err != nil {
		t.Fatal(err)
	}
	if ocInfo.ActiveModel != "openai/gpt-5" {
		t.Fatalf("unexpected updated opencode info: %#v", ocInfo)
	}
	ocRaw, err := os.ReadFile(ocFile)
	if err != nil || !strings.Contains(string(ocRaw), "pencil") || !strings.Contains(string(ocRaw), `"small_model": "openai/gpt-5-mini"`) {
		t.Fatalf("opencode save dropped or failed to persist fields: %s (%v)", ocRaw, err)
	}

	if gotPath, err := ResolveExternalOpenTarget(home, env, "opencode", "file"); err != nil || gotPath != ocFile {
		t.Fatalf("unexpected ResolveExternalOpenTarget file: %q err=%v", gotPath, err)
	}
	if _, err := ResolveExternalOpenTarget(home, env, "unknown", "dir"); err == nil {
		t.Fatal("accepted unknown provider in ResolveExternalOpenTarget")
	}
}
