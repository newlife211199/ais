package core

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type AccountKind int

const (
	AccountRegistered AccountKind = iota
	AccountDefault
	AccountUnlinked
)

type AccountEntry struct {
	Provider     string      `json:"provider"`
	Name         string      `json:"name"`
	Email        string      `json:"email"`
	Kind         AccountKind `json:"kind"`
	Active       bool        `json:"active"`
	IsDefaultDir bool        `json:"isDefaultDir"`
	DataDir      string      `json:"dataDir"`
	Source       string      `json:"source"`
	PermissionOK bool        `json:"permissionOk"`
	Profile      Profile     `json:"profile"`
}

type ProviderInventory struct {
	Provider   string         `json:"provider"`
	Registered []AccountEntry `json:"registered"`
	Default    *AccountEntry  `json:"default,omitempty"`
	Unlinked   []AccountEntry `json:"unlinked"`
}

type AccountInventory struct {
	Groups          []ProviderInventory `json:"groups"`
	RegisteredCount int                 `json:"registeredCount"`
}

var MenuProviders = []string{"agy", "codex", "claude", "opencode"}

func ProviderTitle(id string) string {
	switch id {
	case "agy":
		return "ANTIGRAVITY"
	case "codex":
		return "CODEX"
	case "claude":
		return "CLAUDE CODE"
	case "opencode":
		return "OPENCODE"
	default:
		return strings.ToUpper(id)
	}
}

func SortProfiles(p []Profile) {
	sort.Slice(p, func(i, j int) bool {
		if p[i].Provider != p[j].Provider {
			return p[i].Provider < p[j].Provider
		}
		return p[i].Name < p[j].Name
	})
}

func SourceRoot(env []string, home string, p Adapter) string {
	if x := EnvValue(env, p.EnvKey); x != "" {
		return x
	}
	if p.ID == "agy" {
		return home + string(os.PathSeparator) + ".gemini" + string(os.PathSeparator) + "antigravity-cli"
	}
	if p.ID == "opencode" {
		if xdg := EnvValue(env, "XDG_CONFIG_HOME"); xdg != "" {
			return xdg + string(os.PathSeparator) + "opencode"
		}
		return home + string(os.PathSeparator) + ".config" + string(os.PathSeparator) + "opencode"
	}
	return home + string(os.PathSeparator) + "." + p.ID
}

func RegisteredAccountPaths(s *Store, home string, st State) map[string]string {
	out := map[string]string{}
	for _, prof := range st.Profiles {
		root, err := s.ProfileRoot(prof)
		if err != nil {
			continue
		}
		effective := root
		switch prof.Provider {
		case "agy":
			if data, _, err := AgyDataRoot(root, home); err == nil {
				effective = data
			}
		case "codex":
			if data, _, err := CodexDataRoot(root, s.Root); err == nil {
				effective = data
			}
		case "claude":
			if data, _, err := ClaudeDataRoot(root, s.Root); err == nil {
				effective = data
			}
		}
		out[prof.Provider+"\x00"+CanonicalDir(effective)] = prof.Name
	}
	return out
}

func UnlinkedAccounts(s *Store, home string, env []string, self string, st State, provider string) []DiscoveredAccount {
	regPaths := RegisteredAccountPaths(s, home, st)
	var out []DiscoveredAccount
	for _, acc := range DiscoverAccounts(home, EnvValue(env, "PATH"), self) {
		if provider != "" && acc.Provider != provider {
			continue
		}
		if _, exists := regPaths[acc.Provider+"\x00"+CanonicalDir(acc.DataDir)]; !exists {
			out = append(out, acc)
		}
	}
	return out
}

// CollectAccountInventory builds the unified, provider-grouped view of registered
// profiles, Original CLI defaults, and discovered unlinked accounts in one pass.
func CollectAccountInventory(s *Store, home string, env []string, self string, st State, filterProvider string) AccountInventory {
	profiles := append([]Profile(nil), st.Profiles...)
	SortProfiles(profiles)
	unlinked := UnlinkedAccounts(s, home, env, self, st, filterProvider)

	providers := MenuProviders
	if filterProvider != "" {
		providers = []string{filterProvider}
	}
	defaultCanonicals := make(map[string]string, len(providers))
	for _, id := range providers {
		if p, err := AdapterFor(id); err == nil {
			defaultCanonicals[id] = CanonicalDir(DefaultSourceRoot(s, env, home, p))
		}
	}

	inv := AccountInventory{Groups: make([]ProviderInventory, 0, len(providers))}
	for _, id := range providers {
		group := ProviderInventory{Provider: id}
		for _, prof := range profiles {
			if prof.Provider != id {
				continue
			}
			email := ""
			dataDir := ""
			if resolved, ok := ProfileDataRoot(s, home, prof); ok {
				dataDir = resolved
				email = ResolveAccountIdentity(env, home, id, resolved, false)
			}
			group.Registered = append(group.Registered, AccountEntry{
				Provider: id,
				Name:     prof.Name,
				Email:    email,
				Kind:     AccountRegistered,
				Active:   st.Active[id] == prof.Name,
				DataDir:  dataDir,
				Profile:  prof,
			})
		}
		if len(group.Registered) > 0 {
			defaultEmail := ""
			defaultDir := ""
			if p, err := AdapterFor(id); err == nil {
				cleanEnv, _ := DefaultEnv(s, env, p)
				if cleanEnv == nil {
					cleanEnv = StripEnvKeys(env, p.EnvKey)
				}
				defaultDir = SourceRoot(cleanEnv, home, p)
				defaultEmail = ResolveAccountIdentity(cleanEnv, home, id, defaultDir, true)
			}
			group.Default = &AccountEntry{
				Provider: id,
				Name:     "default",
				Email:    defaultEmail,
				Kind:     AccountDefault,
				Active:   st.Active[id] == "",
				DataDir:  defaultDir,
			}
		}
		for _, acc := range unlinked {
			if acc.Provider != id {
				continue
			}
			group.Unlinked = append(group.Unlinked, AccountEntry{
				Provider:     id,
				Name:         acc.SuggestedName,
				Email:        acc.Email,
				Kind:         AccountUnlinked,
				IsDefaultDir: CanonicalDir(acc.DataDir) == defaultCanonicals[id],
				DataDir:      acc.DataDir,
				Source:       acc.Source,
				PermissionOK: acc.PermissionOK,
			})
		}
		inv.RegisteredCount += len(group.Registered)
		inv.Groups = append(inv.Groups, group)
	}
	return inv
}

func (inv AccountInventory) Group(provider string) ProviderInventory {
	for _, g := range inv.Groups {
		if g.Provider == provider {
			return g
		}
	}
	return ProviderInventory{Provider: provider}
}

func (inv AccountInventory) MenuChoices() []Profile {
	var choices []Profile
	for _, g := range inv.Groups {
		if len(g.Registered) == 0 {
			continue
		}
		for _, entry := range g.Registered {
			choices = append(choices, entry.Profile)
		}
		choices = append(choices, Profile{Provider: g.Provider, Name: "default"})
	}
	return choices
}

func (inv AccountInventory) IdentityMap() map[string]string {
	out := make(map[string]string)
	for _, g := range inv.Groups {
		for _, entry := range g.Registered {
			if entry.Email != "" {
				out[entry.Provider+"\x00"+entry.Name] = entry.Email
			}
		}
		if g.Default != nil && g.Default.Email != "" {
			out[g.Provider+"\x00default"] = g.Default.Email
		}
	}
	return out
}

func (inv AccountInventory) AllRegistered() []AccountEntry {
	var out []AccountEntry
	for _, g := range inv.Groups {
		out = append(out, g.Registered...)
	}
	return out
}

func (inv AccountInventory) AllUnlinked() []AccountEntry {
	var out []AccountEntry
	for _, g := range inv.Groups {
		out = append(out, g.Unlinked...)
	}
	return out
}

func (g ProviderInventory) VisibleUnlinked() []accountEntryAlias {
	if len(g.Registered) == 0 {
		return g.Unlinked
	}
	var out []AccountEntry
	for _, entry := range g.Unlinked {
		if !entry.IsDefaultDir {
			out = append(out, entry)
		}
	}
	return out
}

type accountEntryAlias = AccountEntry

// DefaultEnv returns env with any AIS-inherited managed profile variables
// stripped so default/Original CLI operations resolve the native default account.
func DefaultEnv(s *Store, base []string, p Adapter) ([]string, error) {
	if s == nil {
		return base, nil
	}
	inherited, err := s.InheritedRoot(p.ID, EnvValue(base, p.EnvKey))
	if err != nil {
		return nil, err
	}
	if inherited == "" {
		return base, nil
	}
	if p.ID == "agy" {
		return StripEnvKeys(base, p.EnvKey, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE"), nil
	}
	if p.ID == "opencode" {
		return StripEnvKeys(base, p.EnvKey, "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "OPENCODE_DISABLE_AUTOUPDATE"), nil
	}
	return StripEnvKeys(base, p.EnvKey), nil
}

// DefaultSourceRoot resolves the provider's native default directory, ignoring
// any AIS-inherited managed profile environment variable.
func DefaultSourceRoot(s *Store, env []string, home string, p Adapter) string {
	cleanEnv, err := DefaultEnv(s, env, p)
	if err != nil {
		cleanEnv = StripEnvKeys(env, p.EnvKey)
	}
	return SourceRoot(cleanEnv, home, p)
}

// DefaultCredentialPath returns the provider's native default credential file path.
func DefaultCredentialPath(s *Store, home string, env []string, provider string) string {
	p, err := AdapterFor(provider)
	if err != nil {
		return ""
	}
	dir := DefaultSourceRoot(s, env, home, p)
	switch provider {
	case "agy":
		return filepath.Join(dir, "antigravity-oauth-token")
	case "codex":
		return filepath.Join(dir, "auth.json")
	case "claude":
		return filepath.Join(dir, ".credentials.json")
	default:
		return ""
	}
}

// HasDefaultAccountCredential reports whether the provider's Original CLI account
// appears to have a saved native identity or credential file.
func HasDefaultAccountCredential(s *Store, home string, env []string, provider string, def *AccountEntry) bool {
	if def != nil && def.Email != "" {
		return true
	}
	if provider == "opencode" {
		dataHome := EnvValue(env, "XDG_DATA_HOME")
		if dataHome == "" && filepath.IsAbs(home) {
			dataHome = filepath.Join(home, ".local", "share")
		}
		if dataHome != "" {
			if info, err := os.Lstat(filepath.Join(dataHome, "opencode", "opencode.db")); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
				return true
			}
		}
		return false
	}
	p, err := AdapterFor(provider)
	if err != nil {
		return false
	}
	cleanEnv, err := DefaultEnv(s, env, p)
	if err != nil {
		cleanEnv = StripEnvKeys(env, p.EnvKey)
	}
	dir := SourceRoot(cleanEnv, home, p)
	if ResolveAccountIdentity(cleanEnv, home, provider, dir, true) != "" {
		return true
	}
	credPath := DefaultCredentialPath(s, home, cleanEnv, provider)
	if credPath == "" {
		return false
	}
	info, err := os.Lstat(credPath)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular()
}
