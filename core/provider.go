package core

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

// ProviderAdapter separates native authentication from AIS registry operations.
// Additional providers must demonstrate independent credential/refresh storage.
type ProviderAdapter interface {
	Supported() error
	Environment([]string, string) ([]string, error)
	Seed(string, string) error
	Authenticate(context.Context, string, []string, io.Reader, io.Writer, io.Writer) error
}

// Adapter implements ProviderAdapter for codex, claude, and agy.
type Adapter struct {
	ID         string
	EnvKey     string
	LoginArgs  []string
	LogoutArgs []string
	StatusArgs []string
	Assets     []string
	Conflicts  []string
}

var _ ProviderAdapter = Adapter{}

func AdapterFor(id string) (Adapter, error) {
	common := []string{"skills", "hooks", "plugins", "agents"}
	switch id {
	case "codex":
		return Adapter{
			ID:         id,
			EnvKey:     "CODEX_HOME",
			LoginArgs:  []string{"login"},
			LogoutArgs: []string{"logout"},
			StatusArgs: []string{"login", "status"},
			Assets:     append(common, "config.toml", "AGENTS.md", "AGENTS.override.md", "rules", "prompts", "instructions.md", "hooks.json"),
			Conflicts:  []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN", "OPENAI_IDENTITY_TOKEN", "OPENAI_IDENTITY_TOKEN_FILE", "OPENAI_IDENTITY_TOKEN_SOURCE"},
		}, nil
	case "claude":
		return Adapter{
			ID:         id,
			EnvKey:     "CLAUDE_CONFIG_DIR",
			LoginArgs:  []string{"auth", "login", "--claudeai"},
			LogoutArgs: []string{"auth", "logout"},
			StatusArgs: []string{"auth", "status"},
			Assets:     append(common, "settings.json", "settings.local.json", "CLAUDE.md", "CLAUDE.local.md", "commands", "rules", "output-styles"),
			Conflicts:  []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR", "CLAUDE_SECURESTORAGE_CONFIG_DIR", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_BASE_URL"},
		}, nil
	case "agy":
		return Adapter{
			ID:         id,
			EnvKey:     "AIS_AGY_PROFILE_ROOT",
			LoginArgs:  []string{"acp", "--login"},
			LogoutArgs: []string{"logout"},
			StatusArgs: []string{"models"},
			Assets:     []string{"settings.json", "keybindings.json"},
			Conflicts:  []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE", "AGY_ADC_AUTH", "AGY_CDE_ENTERPRISE_AUTH", "AGY_CDE_SEAMLESS_AUTH", "AGY_ACCOUNT", "AGY_LLM_GATEWAY_API_KEY", "AGY_LLM_GATEWAY_CLIENT_KEY", "GEMINI_HOME", "ANTIGRAVITY_GEMINI_DIR", "ANTIGRAVITY_APP_DATA_DIR", "ANTIGRAVITY_CREDENTIAL_SCOPE", "ANTIGRAVITY_CONFIG_REL_DIR"},
		}, nil
	case "opencode":
		return Adapter{
			ID:         id,
			EnvKey:     "AIS_OPENCODE_PROFILE_ROOT",
			LoginArgs:  []string{"auth", "login", "--standalone"},
			LogoutArgs: []string{"auth", "logout", "--standalone"},
			StatusArgs: []string{"auth", "list", "--format", "json", "--standalone"},
			Assets:     []string{"opencode.json", "skills", "agent", "agents", "command", "commands", "plugin", "plugins"},
			Conflicts:  []string{"OPENCODE_API_KEY", "OPENCODE_CONFIG_DIR", "OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT", "OPENCODE_CLI_CONFIG_CONTENT", "OPENCODE_DB"},
		}, nil
	default:
		return Adapter{}, errors.New("unknown provider; use codex, claude, agy or opencode")
	}
}

func (p Adapter) Supported() error {
	if p.ID == "agy" && runtime.GOOS != "darwin" {
		return errors.New("managed Antigravity profiles are verified only on macOS with agy >= 1.5.27")
	}
	return nil
}

func (p Adapter) Environment(base []string, root string) ([]string, error) {
	if err := p.Supported(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(base)+1)
	for _, v := range base {
		k, value, _ := strings.Cut(v, "=")
		for _, conflict := range p.Conflicts {
			if k == conflict && value != "" {
				return nil, fmt.Errorf("%s overrides isolated account authentication; unset it before using AIS profiles", k)
			}
		}
		if k != p.EnvKey &&
			(p.ID != "agy" || (k != "AGY_CLI_FORCE_FILE_TOKEN_STORAGE" && k != "AGY_CLI_DISABLE_AUTO_UPDATE")) &&
			(p.ID != "opencode" || (k != "XDG_CONFIG_HOME" && k != "XDG_DATA_HOME" && k != "XDG_STATE_HOME" && k != "XDG_CACHE_HOME" && k != "OPENCODE_DISABLE_AUTOUPDATE")) {
			out = append(out, v)
		}
	}
	out = append(out, p.EnvKey+"="+root)
	if p.ID == "agy" {
		out = append(out, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true")
	} else if p.ID == "opencode" {
		xdgBase := filepath.Join(root, "xdg")
		out = append(out,
			"XDG_CONFIG_HOME="+filepath.Join(xdgBase, "config"),
			"XDG_DATA_HOME="+filepath.Join(xdgBase, "data"),
			"XDG_STATE_HOME="+filepath.Join(xdgBase, "state"),
			"XDG_CACHE_HOME="+filepath.Join(xdgBase, "cache"),
			"OPENCODE_DISABLE_AUTOUPDATE=true",
		)
	}
	return out, nil
}

func (p Adapter) NativeArgs(root string, env, args []string) ([]string, error) {
	if p.ID != "agy" {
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
	home := EnvValue(env, "HOME")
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
	_, linkedDir, err := AgyDataRoot(root, home)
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

func FindNative(name, pathEnv, self string) (string, error) {
	var selfInfo os.FileInfo
	if self != "" {
		var err error
		selfInfo, err = os.Stat(self)
		if err != nil {
			return "", err
		}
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
		if e != nil || !info.Mode().IsRegular() || (selfInfo != nil && os.SameFile(selfInfo, info)) {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0 {
			continue
		}
		return path, nil
	}
	return "", fmt.Errorf("native %s CLI not found on absolute PATH entries (AIS shims are skipped); install the official CLI", name)
}

func (p Adapter) CheckVersion(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, "--version")
	b, e := c.Output()
	if e != nil {
		return fmt.Errorf("cannot check native %s version", p.ID)
	}
	text := strings.TrimSpace(string(b))
	var major, minor, patch int
	if p.ID == "codex" {
		text = strings.TrimPrefix(text, "codex-cli ")
	} else if p.ID == "opencode" {
		text = strings.TrimPrefix(text, "opencode ")
		text = strings.TrimPrefix(text, "v")
	}
	if _, e = fmt.Sscanf(text, "%d.%d.%d", &major, &minor, &patch); e != nil {
		return errors.New("unrecognized native CLI version")
	}
	if (p.ID == "agy" && (major < 1 || (major == 1 && (minor < 5 || (minor == 5 && patch < 27))))) ||
		(p.ID == "codex" && major == 0 && minor < 172) ||
		(p.ID == "claude" && (major < 2 || (major == 2 && (minor < 1 || (minor == 1 && patch < 334))))) {
		return fmt.Errorf("native %s is older than the AIS verified baseline; update the official CLI", p.ID)
	}
	return nil
}

func (p Adapter) Authenticate(ctx context.Context, path string, env []string, in io.Reader, out, stderr io.Writer) error {
	// Capability checks belong at the native execution boundary as well as in
	// commands: an unsupported adapter must never start a shared-store login.
	if err := p.Supported(); err != nil {
		return err
	}
	if err := p.CheckVersion(ctx, path); err != nil {
		return err
	}
	loginArgs := p.LoginArgs
	if p.ID == "agy" {
		root := EnvValue(env, p.EnvKey)
		args, err := p.NativeArgs(root, env, nil)
		if err != nil {
			return err
		}
		loginArgs = []string{"acp", "--login", "--gemini-dir=" + filepath.Join(EnvValue(env, "HOME"), ".gemini"), "--app-data-dir=" + strings.TrimPrefix(args[0], "--app_data_dir=")}
	}
	c := exec.CommandContext(ctx, path, loginArgs...)
	c.Env = env
	c.Stdin = in
	c.Stdout = out
	c.Stderr = stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("native %s login did not complete; previous account remains unchanged", p.ID)
	}
	if !p.LoggedIn(ctx, path, env) {
		return fmt.Errorf("native %s did not confirm the supported OAuth login; previous account remains unchanged", p.ID)
	}
	return nil
}

// Logout runs the native provider CLI logout command in the provided environment.
func (p Adapter) Logout(ctx context.Context, path string, env []string) error {
	if len(p.LogoutArgs) == 0 {
		return fmt.Errorf("native %s logout is not configured", p.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, path, p.LogoutArgs...)
	c.Env = env
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	if err := c.Run(); err != nil {
		return fmt.Errorf("native %s logout failed", p.ID)
	}
	return nil
}

func (p Adapter) LoggedIn(ctx context.Context, path string, env []string) bool {
	if p.Supported() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	statusArgs := p.StatusArgs
	if p.ID == "agy" {
		if p.CheckVersion(ctx, path) != nil {
			return false
		}
		root := EnvValue(env, p.EnvKey)
		credential, err := p.CredentialPath(root, env)
		if err != nil || PrivatePath(credential, false) != nil {
			return false
		}
		statusArgs, err = p.NativeArgs(root, env, statusArgs)
		if err != nil {
			return false
		}
	}
	c := exec.CommandContext(ctx, path, statusArgs...)
	c.Env = env
	if p.ID == "agy" {
		return c.Run() == nil
	}
	if p.ID == "codex" {
		b, err := c.CombinedOutput()
		return err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "Logged in using ChatGPT")
	}
	if p.ID == "opencode" {
		b, err := c.Output()
		if err != nil {
			return false
		}
		var items []json.RawMessage
		return json.Unmarshal(b, &items) == nil && len(items) > 0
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

func EnvValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, _ := strings.Cut(env[i], "=")
		if k == key {
			return v
		}
	}
	return ""
}

func StripEnvKeys(env []string, keys ...string) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		k, _, _ := strings.Cut(item, "=")
		drop := false
		for _, key := range keys {
			if k == key {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, item)
		}
	}
	return out
}
