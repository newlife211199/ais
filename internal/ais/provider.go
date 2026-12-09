package ais

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// providerAdapter separates native authentication from AIS registry operations.
// Additional providers must demonstrate independent credential/refresh storage.
type providerAdapter interface {
	supported() error
	environment([]string, string) ([]string, error)
	seed(string, string) error
	authenticate(context.Context, string, []string, io.Reader, io.Writer, io.Writer) error
}
type adapter struct {
	id, envKey            string
	loginArgs, statusArgs []string
	assets                []string
	conflicts             []string
}

var _ providerAdapter = adapter{}

func adapterFor(id string) (adapter, error) {
	common := []string{"skills", "hooks", "plugins", "agents"}
	switch id {
	case "codex":
		return adapter{id: id, envKey: "CODEX_HOME", loginArgs: []string{"login"}, statusArgs: []string{"login", "status"}, assets: append(common, "config.toml", "AGENTS.md", "AGENTS.override.md", "rules", "prompts", "instructions.md", "hooks.json"), conflicts: []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN", "OPENAI_IDENTITY_TOKEN", "OPENAI_IDENTITY_TOKEN_FILE", "OPENAI_IDENTITY_TOKEN_SOURCE"}}, nil
	case "claude":
		return adapter{id: id, envKey: "CLAUDE_CONFIG_DIR", loginArgs: []string{"auth", "login", "--claudeai"}, statusArgs: []string{"auth", "status"}, assets: append(common, "settings.json", "settings.local.json", "CLAUDE.md", "CLAUDE.local.md", "commands", "rules", "output-styles"), conflicts: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", "CLAUDE_SECURESTORAGE_CONFIG_DIR", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_BASE_URL"}}, nil
	case "agy":
		return adapter{id: id, envKey: "AIS_AGY_PROFILE_ROOT", loginArgs: []string{"acp", "--login"}, statusArgs: []string{"models"}, assets: []string{"settings.json", "keybindings.json"}, conflicts: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE", "AGY_ADC_AUTH", "AGY_CDE_ENTERPRISE_AUTH", "AGY_CDE_SEAMLESS_AUTH", "AGY_ACCOUNT", "AGY_LLM_GATEWAY_API_KEY", "AGY_LLM_GATEWAY_CLIENT_KEY", "GEMINI_HOME", "ANTIGRAVITY_GEMINI_DIR", "ANTIGRAVITY_APP_DATA_DIR", "ANTIGRAVITY_CREDENTIAL_SCOPE", "ANTIGRAVITY_CONFIG_REL_DIR"}}, nil
	default:
		return adapter{}, errors.New("unknown provider; use codex, claude or agy")
	}
}
func (p adapter) supported() error {
	if p.id == "agy" && runtime.GOOS != "darwin" {
		return errors.New("managed Antigravity profiles are verified only on macOS with agy 1.5.27")
	}
	return nil
}
func (p adapter) environment(base []string, root string) ([]string, error) {
	if err := p.supported(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(base)+1)
	for _, v := range base {
		k, value, _ := strings.Cut(v, "=")
		for _, conflict := range p.conflicts {
			if k == conflict && value != "" {
				return nil, fmt.Errorf("%s overrides isolated account authentication; unset it before using AIS profiles", k)
			}
		}
		if k != p.envKey && (p.id != "agy" || (k != "AGY_CLI_FORCE_FILE_TOKEN_STORAGE" && k != "AGY_CLI_DISABLE_AUTO_UPDATE")) {
			out = append(out, v)
		}
	}
	out = append(out, p.envKey+"="+root)
	if p.id == "agy" {
		out = append(out, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true")
	}
	return out, nil
}
func (p adapter) nativeArgs(root string, env, args []string) ([]string, error) {
	if p.id != "agy" {
		return args, nil
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		flag := strings.TrimLeft(arg, "-")
		for _, key := range []string{"app_data_dir", "app-data-dir", "gemini_dir", "gemini-dir"} {
			if flag == key || strings.HasPrefix(flag, key+"=") {
				return nil, errors.New("native Antigravity directory override would bypass the selected AIS account")
			}
		}
	}
	home := envValue(env, "HOME")
	if home == "" || !filepath.IsAbs(home) || !filepath.IsAbs(root) {
		return nil, errors.New("antigravity account root requires absolute HOME and profile paths")
	}
	gemini := filepath.Join(home, ".gemini")
	if info, err := os.Lstat(gemini); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, errors.New("native Gemini base must be a real directory")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	rel, err := filepath.Rel(gemini, root)
	if err != nil {
		return nil, err
	}
	_, linkedDir, err := agyDataRoot(root, home)
	if err != nil {
		return nil, err
	}
	if linkedDir != "" {
		rel = linkedDir
	}
	if len(args) > 0 && args[0] == "acp" {
		return append([]string{"acp", "--gemini-dir=" + filepath.Join(home, ".gemini"), "--app-data-dir=" + rel}, args[1:]...), nil
	}
	return append([]string{"--app_data_dir=" + rel}, args...), nil
}
func findNative(name, pathEnv, self string) (string, error) {
	selfInfo, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	for _, dir := range filepath.SplitList(pathEnv) {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		resolved, resolveErr := filepath.EvalSymlinks(path)
		if resolveErr == nil && (filepath.Base(resolved) == "ais" || filepath.Base(resolved) == "ais.exe") {
			continue
		}
		info, e := os.Stat(path)
		if e != nil || !info.Mode().IsRegular() || os.SameFile(selfInfo, info) {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
			continue
		}
		return path, nil
	}
	return "", fmt.Errorf("native %s CLI not found on absolute PATH entries (AIS shims are skipped); install the official CLI", name)
}
func (p adapter) checkVersion(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, "--version")
	b, e := c.Output()
	if e != nil {
		return fmt.Errorf("cannot check native %s version", p.id)
	}
	text := strings.TrimSpace(string(b))
	var major, minor, patch int
	if p.id == "codex" {
		text = strings.TrimPrefix(text, "codex-cli ")
	}
	if _, e = fmt.Sscanf(text, "%d.%d.%d", &major, &minor, &patch); e != nil {
		return errors.New("unrecognized native CLI version")
	}
	if p.id == "agy" && (major != 1 || minor != 5 || patch != 27) {
		return errors.New("native agy version changed; AIS account isolation is verified only for 1.5.27")
	}
	if (p.id == "codex" && major == 0 && minor < 172) || (p.id == "claude" && (major < 2 || (major == 2 && (minor < 1 || (minor == 1 && patch < 334))))) {
		return fmt.Errorf("native %s is older than the AIS verified baseline; update the official CLI", p.id)
	}
	return nil
}
func (p adapter) authenticate(ctx context.Context, path string, env []string, in io.Reader, out, stderr io.Writer) error {
	// Capability checks belong at the native execution boundary as well as in
	// commands: an unsupported adapter must never start a shared-store login.
	if err := p.supported(); err != nil {
		return err
	}
	if err := p.checkVersion(ctx, path); err != nil {
		return err
	}
	loginArgs := p.loginArgs
	if p.id == "agy" {
		root := envValue(env, p.envKey)
		args, err := p.nativeArgs(root, env, nil)
		if err != nil {
			return err
		}
		loginArgs = []string{"acp", "--login", "--gemini-dir=" + filepath.Join(envValue(env, "HOME"), ".gemini"), "--app-data-dir=" + strings.TrimPrefix(args[0], "--app_data_dir=")}
	}
	c := exec.CommandContext(ctx, path, loginArgs...)
	c.Env = env
	c.Stdin = in
	c.Stdout = out
	c.Stderr = stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("native %s login did not complete; previous account remains unchanged", p.id)
	}
	if !p.loggedIn(ctx, path, env) {
		return fmt.Errorf("native %s did not confirm the supported OAuth login; previous account remains unchanged", p.id)
	}
	return nil
}
func (p adapter) loggedIn(ctx context.Context, path string, env []string) bool {
	if p.supported() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	statusArgs := p.statusArgs
	if p.id == "agy" {
		if p.checkVersion(ctx, path) != nil {
			return false
		}
		root := envValue(env, p.envKey)
		credential, err := p.credentialPath(root, env)
		if err != nil || privatePath(credential, false) != nil {
			return false
		}
		statusArgs, err = p.nativeArgs(root, env, statusArgs)
		if err != nil {
			return false
		}
	}
	c := exec.CommandContext(ctx, path, statusArgs...)
	c.Env = env
	if p.id == "agy" {
		return c.Run() == nil
	}
	if p.id == "codex" {
		b, err := c.CombinedOutput()
		return err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "Logged in using ChatGPT")
	}
	b, err := c.Output()
	if err != nil {
		return false
	}
	var st struct {
		LoggedIn    bool   `json:"loggedIn"`
		AuthMethod  string `json:"authMethod"`
		APIProvider string `json:"apiProvider"`
	}
	if json.Unmarshal(b, &st) != nil {
		return false
	}
	return st.LoggedIn && (st.AuthMethod == "oauth_token" || st.AuthMethod == "claude.ai") && st.APIProvider == "firstParty"
}
