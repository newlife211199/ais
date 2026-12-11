package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExternalProviderInstall describes one CLI executable or macOS .app bundle mapped to an external AI provider.
type ExternalProviderInstall struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // "cli" or "app"
	Path string `json:"path"`
}

// ExternalProviderInfo groups discovered installations and safe local metadata for non-core AI providers.
type ExternalProviderInfo struct {
	ID             string                    `json:"id"`
	Title          string                    `json:"title"`
	Isolation      string                    `json:"isolation"`
	Inspectable    bool                      `json:"inspectable"`
	Configurable   bool                      `json:"configurable"`
	ConfigDir      string                    `json:"configDir,omitempty"`
	ConfigFile     string                    `json:"configFile,omitempty"`
	Account        string                    `json:"account,omitempty"`
	ActiveModel    string                    `json:"activeModel,omitempty"`
	Summary        string                    `json:"summary"`
	CapabilityNote string                    `json:"capabilityNote"`
	Error          string                    `json:"error,omitempty"`
	Installations  []ExternalProviderInstall `json:"installations"`
}

// ExternalProviderConfig exposes non-secret editable configuration fields for supported external CLIs.
type ExternalProviderConfig struct {
	ID              string `json:"id"`
	ConfigFile      string `json:"configFile"`
	Model           string `json:"model"`
	SmallModel      string `json:"smallModel"`
	Mode            string `json:"mode"`
	Share           string `json:"share"`
	VimMode         bool   `json:"vimMode"`
	ShowLineNumbers bool   `json:"showLineNumbers"`
	Notifications   bool   `json:"notifications"`
	MaxMode         bool   `json:"maxMode"`
	Autoupdate      bool   `json:"autoupdate"`
}

type externalProviderSpec struct {
	id             string
	title          string
	isolation      string
	inspectable    bool
	matches        []string
	configRel      []string
	capabilityNote string
}

var externalProviderSpecs = []externalProviderSpec{
	{
		id:             "cursor",
		title:          "Cursor",
		isolation:      "Keychain",
		inspectable:    true,
		matches:        []string{"Cursor.app", "cursor", "cursor-agent"},
		configRel:      []string{".cursor"},
		capabilityNote: "Stores logins in macOS Keychain; CURSOR_CONFIG_DIR covers config only, not separate accounts.",
	},
	{
		id:             "opencode",
		title:          "OpenCode",
		isolation:      "Isolatable",
		inspectable:    true,
		matches:        []string{"OpenCode.app", "opencode"},
		configRel:      []string{".config/opencode", ".local/share/opencode"},
		capabilityNote: "Supports XDG_CONFIG_HOME / XDG_DATA_HOME / OPENCODE_CONFIG_DIR isolation and built-in 'opencode auth switch'.",
	},
	{
		id:             "gemini",
		title:          "Gemini CLI",
		isolation:      "File + Env",
		inspectable:    true,
		matches:        []string{"gemini"},
		configRel:      []string{".gemini"},
		capabilityNote: "Reads active account metadata from ~/.gemini/google_accounts.json and respects GEMINI_HOME.",
	},
	{
		id:             "copilot",
		title:          "GitHub Copilot",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"copilot"},
		configRel:      []string{".copilot"},
		capabilityNote: "GitHub Copilot CLI detected locally; account tokens are managed by Copilot / GitHub CLI.",
	},
	{
		id:             "windsurf",
		title:          "Windsurf",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"Windsurf.app", "windsurf"},
		configRel:      []string{".codeium/windsurf"},
		capabilityNote: "Windsurf IDE / CLI detected locally; credentials remain managed natively by Windsurf.",
	},
	{
		id:             "ollama",
		title:          "Ollama",
		isolation:      "Local",
		inspectable:    true,
		matches:        []string{"Ollama.app", "ollama"},
		configRel:      []string{".ollama"},
		capabilityNote: "Local model runtime (~/.ollama); no cloud account or rate quota applies.",
	},
	{
		id:             "kiro",
		title:          "Kiro",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"Kiro.app", "kiro", "kiro-cli"},
		configRel:      []string{".kiro"},
		capabilityNote: "Kiro IDE / CLI detected locally; authentication remains natively managed.",
	},
	{
		id:             "trae",
		title:          "Trae",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"Trae.app", "trae"},
		configRel:      []string{".trae"},
		capabilityNote: "Trae IDE / CLI detected locally; authentication remains natively managed.",
	},
	{
		id:             "zed",
		title:          "Zed AI",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"Zed.app", "zed"},
		configRel:      []string{".config/zed"},
		capabilityNote: "Zed editor detected locally; AI provider credentials are stored by Zed.",
	},
	{
		id:             "qwen",
		title:          "Qwen Code",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"qwen"},
		configRel:      []string{".qwen"},
		capabilityNote: "Qwen Code CLI detected locally; multi-profile adapter is not configured.",
	},
	{
		id:             "kimi",
		title:          "Kimi CLI",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"kimi"},
		configRel:      []string{".kimi"},
		capabilityNote: "Kimi CLI detected locally; multi-profile adapter is not configured.",
	},
	{
		id:             "goose",
		title:          "Goose",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"Goose.app", "goose"},
		configRel:      []string{".config/goose"},
		capabilityNote: "Goose agent detected locally; configuration stored under ~/.config/goose.",
	},
	{
		id:             "crush",
		title:          "Crush",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"crush"},
		configRel:      []string{".config/crush"},
		capabilityNote: "Crush CLI detected locally; configuration stored under ~/.config/crush.",
	},
	{
		id:             "aider",
		title:          "Aider",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"aider"},
		configRel:      []string{".aider-desk"},
		capabilityNote: "Aider CLI detected locally; API keys come from shell environment or .aider.conf.yml.",
	},
	{
		id:             "amp",
		title:          "Amp",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"amp"},
		configRel:      []string{".config/amp"},
		capabilityNote: "Amp CLI detected locally; multi-profile adapter is not configured.",
	},
	{
		id:             "droid",
		title:          "Factory Droid",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"droid"},
		configRel:      []string{".factory"},
		capabilityNote: "Factory Droid CLI detected locally; multi-profile adapter is not configured.",
	},
	{
		id:             "cline",
		title:          "Cline",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"cline"},
		configRel:      []string{".cline"},
		capabilityNote: "Cline CLI detected locally; multi-profile adapter is not configured.",
	},
	{
		id:             "roo",
		title:          "Roo Code",
		isolation:      "Inventory",
		inspectable:    false,
		matches:        []string{"roo"},
		configRel:      []string{".roo"},
		capabilityNote: "Roo Code CLI detected locally; multi-profile adapter is not configured.",
	},
}

func isCoreManagedInstall(name string) bool {
	switch name {
	case "agy", "codex", "claude", "opencode", "cursor", "cursor-agent",
		"Antigravity.app", "Antigravity IDE.app", "ChatGPT.app", "Codex.app", "Claude.app", "OpenCode.app", "Cursor.app":
		return true
	default:
		return AgySlotPattern.MatchString(name)
	}
}

func externalSpecForInstall(name string) (externalProviderSpec, bool) {
	for _, spec := range externalProviderSpecs {
		for _, m := range spec.matches {
			if m == name {
				return spec, true
			}
		}
	}
	return externalProviderSpec{}, false
}

func findExternalSpecByID(id string) (externalProviderSpec, bool) {
	for _, spec := range externalProviderSpecs {
		if spec.id == id {
			return spec, true
		}
	}
	return externalProviderSpec{}, false
}

func groupInstalledSpecs(home string, env []string, installed []DiscoveredAI, includeCoreManaged bool) map[string]*ExternalProviderInfo {
	byID := make(map[string]*ExternalProviderInfo, len(externalProviderSpecs))
	for _, item := range installed {
		if !includeCoreManaged && isCoreManagedInstall(item.Name) {
			continue
		}
		spec, ok := externalSpecForInstall(item.Name)
		if !ok {
			continue
		}
		entry, exists := byID[spec.id]
		if !exists {
			entry = &ExternalProviderInfo{
				ID:             spec.id,
				Title:          spec.title,
				Isolation:      spec.isolation,
				Inspectable:    spec.inspectable,
				CapabilityNote: spec.capabilityNote,
			}
			byID[spec.id] = entry
		}
		entry.Installations = append(entry.Installations, ExternalProviderInstall{
			Name: item.Name,
			Kind: item.Kind,
			Path: item.Path,
		})
	}
	for _, entry := range byID {
		if spec, ok := findExternalSpecByID(entry.ID); ok {
			entry.ConfigDir = resolveExternalConfigDir(home, env, spec)
		}
		populateExternalLocalMetadata(entry, home, env)
	}
	return byID
}

// CollectNamedProviderInfo returns grouped metadata for a specific provider ID (such as "cursor")
// when installed or locally configured.
func CollectNamedProviderInfo(home string, env []string, installed []DiscoveredAI, id string) *ExternalProviderInfo {
	byID := groupInstalledSpecs(home, env, installed, true)
	if info := byID[id]; info != nil {
		cp := *info
		return &cp
	}
	return nil
}

// CollectExternalProviders groups non-core AI tools detected on PATH and Applications
// and reads only non-sensitive local configuration metadata (never tokens or secrets).
func CollectExternalProviders(home string, env []string, installed []DiscoveredAI) []ExternalProviderInfo {
	byID := groupInstalledSpecs(home, env, installed, false)
	out := make([]ExternalProviderInfo, 0, len(byID))
	for _, spec := range externalProviderSpecs {
		if entry := byID[spec.id]; entry != nil {
			out = append(out, *entry)
		}
	}
	return out
}

// InspectExternalProvider runs an on-demand, read-only status/auth check for one external provider ID.
func InspectExternalProvider(ctx context.Context, home string, env []string, self, id string) (ExternalProviderInfo, error) {
	spec, ok := findExternalSpecByID(id)
	if !ok {
		return ExternalProviderInfo{}, errors.New("unknown external provider")
	}
	installed := ScanInstalled(home, EnvValue(env, "PATH"), self)
	found := CollectNamedProviderInfo(home, env, installed, id)
	if found == nil {
		return ExternalProviderInfo{}, fmt.Errorf("%s is not currently installed", spec.title)
	}

	pathEnv := EnvValue(env, "PATH")
	switch id {
	case "opencode":
		names, inspectErr := InspectOpenCodeEnvAuth(ctx, env, self)
		if inspectErr != nil {
			found.Error = inspectErr.Error()
			return *found, nil
		}
		if len(names) == 0 {
			found.Account = "No connected integrations"
		} else {
			found.Account = strings.Join(names, ", ")
		}
		found.Summary = buildExternalSummary(found)
	case "cursor":
		native, err := FindNative("cursor-agent", pathEnv, self)
		if err != nil {
			found.Error = "cursor-agent CLI not found on PATH"
			return *found, nil
		}
		if raw, timedOut, runErr := runBoundedExternal(ctx, 12*time.Second, native, []string{"about", "--format", "json"}, env); runErr == nil && !timedOut {
			var ab struct {
				Model            string `json:"model"`
				SubscriptionTier string `json:"subscriptionTier"`
				UserEmail        string `json:"userEmail"`
			}
			if json.Unmarshal(raw, &ab) == nil {
				tier := strings.TrimSpace(ab.SubscriptionTier)
				model := strings.TrimSpace(ab.Model)
				switch {
				case tier != "" && model != "":
					found.ActiveModel = tier + " · " + model
				case model != "":
					found.ActiveModel = model
				case tier != "":
					found.ActiveModel = tier
				}
				if email := CleanDisplayIdentity(ab.UserEmail); email != "" {
					found.Account = email
					found.Summary = buildExternalSummary(found)
					return *found, nil
				}
			}
		}
		raw, timedOut, runErr := runBoundedExternal(ctx, 30*time.Second, native, []string{"status", "--format", "json"}, env)
		if runErr != nil {
			if timedOut {
				found.Error = "Cursor status CLI timed out waiting for server"
			} else {
				found.Error = "Cursor status check failed"
			}
			return *found, nil
		}
		var st struct {
			Status          string `json:"status"`
			IsAuthenticated bool   `json:"isAuthenticated"`
			UserInfo        *struct {
				Email string `json:"email"`
			} `json:"userInfo"`
		}
		if json.Unmarshal(raw, &st) != nil {
			found.Error = "Unrecognized Cursor status response"
			return *found, nil
		}
		if !st.IsAuthenticated {
			found.Account = "Not signed in"
		} else if st.UserInfo != nil && CleanDisplayIdentity(st.UserInfo.Email) != "" {
			found.Account = CleanDisplayIdentity(st.UserInfo.Email)
		} else {
			found.Account = "Authenticated"
		}
		found.Summary = buildExternalSummary(found)
	case "ollama":
		native, err := FindNative("ollama", pathEnv, self)
		if err != nil {
			found.Error = err.Error()
			return *found, nil
		}
		raw, timedOut, runErr := runBoundedExternal(ctx, 4*time.Second, native, []string{"list"}, env)
		if runErr != nil {
			if timedOut {
				found.Error = "Ollama check timed out"
			} else {
				found.Error = "Ollama daemon is not running"
			}
			return *found, nil
		}
		models := parseOllamaListNames(raw)
		if len(models) == 0 {
			found.ActiveModel = "No local models pulled"
		} else {
			found.ActiveModel = fmt.Sprintf("%d models (%s)", len(models), strings.Join(models, ", "))
		}
		found.Summary = buildExternalSummary(found)
	case "gemini":
		populateExternalLocalMetadata(found, home, env)
	}
	return *found, nil
}

// GetExternalProviderConfig reads non-secret configuration fields for an editable external provider ("cursor" or "opencode").
func GetExternalProviderConfig(home string, env []string, id string) (ExternalProviderConfig, error) {
	cfgFile, err := externalConfigFilePath(home, env, id)
	if err != nil {
		return ExternalProviderConfig{}, err
	}
	out := ExternalProviderConfig{
		ID:         id,
		ConfigFile: cfgFile,
	}
	raw, exists, err := readConfigJSONObject(cfgFile)
	if err != nil {
		return ExternalProviderConfig{}, err
	}
	if !exists {
		if id == "opencode" {
			out.Autoupdate = true
		}
		return out, nil
	}
	switch id {
	case "cursor":
		if m, ok := raw["model"].(map[string]any); ok {
			out.Model = CleanQuotaLabel(stringField(m, "modelId"))
			if out.Model == "" {
				out.Model = CleanQuotaLabel(stringField(m, "displayModelId"))
			}
			out.MaxMode = boolField(m, "maxMode", false)
		}
		if !out.MaxMode {
			out.MaxMode = boolField(raw, "maxMode", false)
		}
		if disp, ok := raw["display"].(map[string]any); ok {
			out.Mode = CleanQuotaLabel(stringField(disp, "mode"))
			out.ShowLineNumbers = boolField(disp, "showLineNumbers", false)
		}
		if ed, ok := raw["editor"].(map[string]any); ok {
			out.VimMode = boolField(ed, "vimMode", false)
		}
		out.Notifications = boolField(raw, "notifications", true)
	case "opencode":
		out.Model = CleanQuotaLabel(stringField(raw, "model"))
		out.SmallModel = CleanQuotaLabel(stringField(raw, "small_model"))
		out.Share = CleanQuotaLabel(stringField(raw, "share"))
		out.Autoupdate = boolField(raw, "autoupdate", true)
	}
	return out, nil
}

// InspectOpenCodeEnvAuth runs `opencode auth list --format json --standalone`
// in the given environment and returns sanitized connected integration names.
func InspectOpenCodeEnvAuth(ctx context.Context, env []string, self string) ([]string, error) {
	native, err := FindNative("opencode", EnvValue(env, "PATH"), self)
	if err != nil {
		return nil, err
	}
	raw, timedOut, runErr := runBoundedExternal(ctx, 8*time.Second, native, []string{"auth", "list", "--format", "json", "--standalone"}, env)
	if runErr != nil {
		if timedOut {
			return nil, errors.New("OpenCode auth check timed out")
		}
		return nil, errors.New("OpenCode auth check failed")
	}
	return parseOpenCodeAuthNames(raw), nil
}

// SaveExternalProviderConfig validates and atomically persists non-secret configuration fields for "cursor" or "opencode".
func SaveExternalProviderConfig(home string, env []string, self string, req ExternalProviderConfig) (ExternalProviderInfo, error) {
	cfgFile, err := externalConfigFilePath(home, env, req.ID)
	if err != nil {
		return ExternalProviderInfo{}, err
	}
	if strings.ContainsAny(req.Model, "\r\n\x00") || strings.ContainsAny(req.SmallModel, "\r\n\x00") {
		return ExternalProviderInfo{}, errors.New("invalid control character in model name")
	}
	model := strings.TrimSpace(CleanQuotaLabel(req.Model))
	smallModel := strings.TrimSpace(CleanQuotaLabel(req.SmallModel))
	mode := strings.TrimSpace(req.Mode)
	share := strings.TrimSpace(req.Share)

	if err := PrivateDir(filepath.Dir(cfgFile)); err != nil {
		// Allow existing non-0700 dirs like ~/.cursor or ~/.config/opencode as long as they are non-symlink owned dirs.
		if _, ok := SafeExternalDir(filepath.Dir(cfgFile), false); !ok {
			return ExternalProviderInfo{}, err
		}
	}
	doc, _, err := readConfigJSONObject(cfgFile)
	if err != nil {
		return ExternalProviderInfo{}, err
	}
	if doc == nil {
		doc = map[string]any{}
	}

	switch req.ID {
	case "cursor":
		if mode != "" && mode != "default" && mode != "zen" {
			return ExternalProviderInfo{}, errors.New("invalid Cursor display mode")
		}
		ed := ensureJSONMap(doc, "editor")
		ed["vimMode"] = req.VimMode
		disp := ensureJSONMap(doc, "display")
		if mode != "" {
			disp["mode"] = mode
		}
		disp["showLineNumbers"] = req.ShowLineNumbers
		doc["notifications"] = req.Notifications
		doc["maxMode"] = req.MaxMode
		if model != "" {
			m := ensureJSONMap(doc, "model")
			prevID := stringField(m, "modelId")
			m["modelId"] = model
			m["displayModelId"] = model
			m["maxMode"] = req.MaxMode
			if prevID != model || stringField(m, "displayName") == "" {
				m["displayName"] = model
				m["displayNameShort"] = model
			}
			sel := ensureJSONMap(doc, "selectedModel")
			sel["modelId"] = model
			doc["hasChangedDefaultModel"] = true
		}
	case "opencode":
		if share != "" && share != "manual" && share != "auto" && share != "disabled" {
			return ExternalProviderInfo{}, errors.New("invalid OpenCode share mode (use manual, auto, or disabled)")
		}
		if model != "" {
			doc["model"] = model
		} else {
			delete(doc, "model")
		}
		if smallModel != "" {
			doc["small_model"] = smallModel
		} else {
			delete(doc, "small_model")
		}
		if share != "" {
			doc["share"] = share
		} else {
			delete(doc, "share")
		}
		doc["autoupdate"] = req.Autoupdate
	}

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ExternalProviderInfo{}, err
	}
	encoded = append(encoded, '\n')
	if err := AtomicWrite(cfgFile, encoded); err != nil {
		return ExternalProviderInfo{}, err
	}

	installed := ScanInstalled(home, EnvValue(env, "PATH"), self)
	for _, item := range CollectExternalProviders(home, env, installed) {
		if item.ID == req.ID {
			return item, nil
		}
	}
	info := ExternalProviderInfo{
		ID:           req.ID,
		Title:        req.ID,
		Configurable: true,
		ConfigDir:    filepath.Dir(cfgFile),
		ConfigFile:   cfgFile,
	}
	populateExternalLocalMetadata(&info, home, env)
	return info, nil
}

// ResolveExternalOpenTarget validates an external provider ID and returns its authoritative config file or directory path.
func ResolveExternalOpenTarget(home string, env []string, id, target string) (string, error) {
	spec, ok := findExternalSpecByID(id)
	if !ok {
		return "", errors.New("unknown external provider")
	}
	if target != "dir" && target != "file" {
		return "", errors.New("invalid open target")
	}
	if target == "file" {
		if cfgFile, err := externalConfigFilePath(home, env, id); err == nil {
			if info, statErr := os.Lstat(cfgFile); statErr == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
				return cfgFile, nil
			}
		}
	}
	dir := resolveExternalConfigDir(home, env, spec)
	if dir == "" {
		if cfgFile, err := externalConfigFilePath(home, env, id); err == nil {
			dir = filepath.Dir(cfgFile)
		}
	}
	if dir == "" {
		return "", fmt.Errorf("no config directory found for %s", spec.title)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		if target == "dir" && (id == "cursor" || id == "opencode") {
			if mkErr := os.MkdirAll(dir, 0700); mkErr == nil {
				return dir, nil
			}
		}
		return "", fmt.Errorf("config directory does not exist: %s", dir)
	}
	return dir, nil
}

func externalConfigFilePath(home string, env []string, id string) (string, error) {
	if !filepath.IsAbs(home) {
		return "", errors.New("absolute HOME directory required")
	}
	switch id {
	case "cursor":
		return filepath.Join(home, ".cursor", "cli-config.json"), nil
	case "opencode":
		if cfg := EnvValue(env, "OPENCODE_CONFIG"); filepath.IsAbs(cfg) {
			return cfg, nil
		}
		if dir := EnvValue(env, "OPENCODE_CONFIG_DIR"); filepath.IsAbs(dir) {
			return filepath.Join(dir, "opencode.json"), nil
		}
		if xdg := EnvValue(env, "XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
			return filepath.Join(xdg, "opencode", "opencode.json"), nil
		}
		return filepath.Join(home, ".config", "opencode", "opencode.json"), nil
	default:
		return "", errors.New("configuration editor is supported only for cursor and opencode")
	}
}

func readConfigJSONObject(path string) (map[string]any, bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, false, errors.New("config file must be a regular non-symlink file")
	}
	if info.Size() > 512<<10 {
		return nil, false, errors.New("config file is too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 512<<10))
	if err != nil {
		return nil, false, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return map[string]any{}, true, nil
	}
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil || doc == nil {
		return nil, false, errors.New("existing config file is not a valid JSON object")
	}
	return doc, true, nil
}

func ensureJSONMap(parent map[string]any, key string) map[string]any {
	if existing, ok := parent[key].(map[string]any); ok && existing != nil {
		return existing
	}
	child := map[string]any{}
	parent[key] = child
	return child
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func boolField(m map[string]any, key string, fallback bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return fallback
}

func runBoundedExternal(ctx context.Context, timeout time.Duration, native string, args, env []string) ([]byte, bool, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, native, args...)
	configureBoundedCommand(cmd)
	cmd.Env = env
	cmd.Stderr = io.Discard
	var out quotaOutput
	cmd.Stdout = &out
	err := cmd.Run()
	return out.Bytes(), errors.Is(cctx.Err(), context.DeadlineExceeded), err
}

func resolveExternalConfigDir(home string, env []string, spec externalProviderSpec) string {
	switch spec.id {
	case "opencode":
		if xdg := EnvValue(env, "XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
			candidate := filepath.Join(xdg, "opencode")
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
	case "gemini":
		if gh := EnvValue(env, "GEMINI_HOME"); filepath.IsAbs(gh) {
			if info, err := os.Stat(gh); err == nil && info.IsDir() {
				return gh
			}
		}
	}
	if !filepath.IsAbs(home) {
		return ""
	}
	for _, rel := range spec.configRel {
		candidate := filepath.Join(home, rel)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

func populateExternalLocalMetadata(info *ExternalProviderInfo, home string, env []string) {
	switch info.ID {
	case "cursor":
		info.Configurable = true
		if cfgPath, err := externalConfigFilePath(home, env, "cursor"); err == nil {
			info.ConfigFile = cfgPath
			if b, ok := readSafeMetadataFile(cfgPath, 512<<10); ok {
				var cfg struct {
					Mode  string `json:"mode"`
					Model *struct {
						DisplayNameShort string `json:"displayNameShort"`
						DisplayModelID   string `json:"displayModelId"`
						ModelID          string `json:"modelId"`
					} `json:"model"`
					AuthInfo *struct {
						Email string `json:"email"`
					} `json:"authInfo"`
				}
				if json.Unmarshal(b, &cfg) == nil {
					if cfg.Model != nil {
						if m := CleanQuotaLabel(cfg.Model.DisplayNameShort); m != "" {
							info.ActiveModel = m
						} else if m := CleanQuotaLabel(cfg.Model.ModelID); m != "" {
							info.ActiveModel = m
						} else if m := CleanQuotaLabel(cfg.Model.DisplayModelID); m != "" {
							info.ActiveModel = m
						}
					}
					if cfg.AuthInfo != nil && info.Account == "" {
						info.Account = CleanDisplayIdentity(cfg.AuthInfo.Email)
					}
				}
			}
		}
	case "opencode":
		info.Configurable = true
		if cfgPath, err := externalConfigFilePath(home, env, "opencode"); err == nil {
			info.ConfigFile = cfgPath
			if b, ok := readSafeMetadataFile(cfgPath, 512<<10); ok {
				var cfg struct {
					Model    string                     `json:"model"`
					Provider map[string]json.RawMessage `json:"provider"`
					MCP      map[string]json.RawMessage `json:"mcp"`
				}
				if json.Unmarshal(b, &cfg) == nil {
					if m := CleanQuotaLabel(cfg.Model); m != "" {
						info.ActiveModel = m
					} else if len(cfg.Provider) > 0 {
						info.ActiveModel = fmt.Sprintf("%d configured provider(s)", len(cfg.Provider))
					} else if len(cfg.MCP) > 0 {
						info.ActiveModel = fmt.Sprintf("%d MCP server(s)", len(cfg.MCP))
					}
				}
			}
		}
	case "gemini":
		if info.ConfigDir != "" {
			if b, ok := readSafeMetadataFile(filepath.Join(info.ConfigDir, "google_accounts.json"), 16<<10); ok {
				var acc struct {
					Active string `json:"active"`
				}
				if json.Unmarshal(b, &acc) == nil {
					info.Account = CleanDisplayIdentity(acc.Active)
				}
			}
		}
	case "ollama":
		if info.ConfigDir != "" {
			manifestsDir := filepath.Join(info.ConfigDir, "models", "manifests")
			if count := countOllamaManifests(manifestsDir); count > 0 {
				info.ActiveModel = fmt.Sprintf("%d local model(s)", count)
			} else {
				info.ActiveModel = "Local runtime"
			}
		}
	}
	info.Summary = buildExternalSummary(info)
}

func buildExternalSummary(info *ExternalProviderInfo) string {
	var parts []string
	if info.Account != "" {
		parts = append(parts, info.Account)
	}
	if info.ActiveModel != "" {
		parts = append(parts, info.ActiveModel)
	}
	switch info.ID {
	case "cursor":
		if info.Account == "" {
			parts = append(parts, "Shared macOS Keychain")
		}
	case "opencode":
		parts = append(parts, "XDG isolatable · opencode auth switch")
	case "gemini":
		if info.ConfigDir != "" {
			parts = append(parts, "~/.gemini")
		}
	}
	if len(parts) == 0 {
		kinds := externalInstallBadge(info.Installations)
		if info.ConfigDir != "" {
			return fmt.Sprintf("%s · %s", kinds, info.ConfigDir)
		}
		return kinds
	}
	return strings.Join(parts, " · ")
}

func externalInstallBadge(installs []ExternalProviderInstall) string {
	hasCLI, hasApp := false, false
	for _, x := range installs {
		if x.Kind == "app" {
			hasApp = true
		} else {
			hasCLI = true
		}
	}
	switch {
	case hasApp && hasCLI:
		return "APP + CLI"
	case hasApp:
		return "APP"
	default:
		return "CLI"
	}
}

func readSafeMetadataFile(path string, maxBytes int64) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes))
	return b, err == nil
}

func countOllamaManifests(dir string) int {
	count := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			count++
			if count >= 64 {
				return fs.SkipAll
			}
		}
		return nil
	})
	return count
}

func parseOpenCodeAuthNames(raw []byte) []string {
	var items []struct {
		Provider string `json:"provider"`
		ID       string `json:"id"`
		Name     string `json:"name"`
		Label    string `json:"label"`
		Method   string `json:"method"`
	}
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, it := range items {
		label := CleanQuotaLabel(it.Provider)
		if label == "" {
			label = CleanQuotaLabel(it.Name)
		}
		if label == "" {
			label = CleanQuotaLabel(it.ID)
		}
		if label == "" {
			continue
		}
		detail := CleanQuotaLabel(it.Label)
		if detail != "" && detail != label {
			label = label + " (" + detail + ")"
		}
		if !seen[label] {
			seen[label] = true
			out = append(out, label)
		}
	}
	return out
}

func parseOllamaListNames(raw []byte) []string {
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) <= 1 {
		return nil
	}
	var out []string
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := CleanQuotaLabel(fields[0])
		if name != "" {
			out = append(out, name)
		}
		if len(out) >= 4 {
			break
		}
	}
	return out
}
