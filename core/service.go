package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type LoginFunc func(ctx context.Context, p Adapter, root string, env []string) error

type Service struct {
	Store *Store
	Home  string
	Env   []string
	Self  string
	Login LoginFunc
}

func NewService(store *Store, home string, env []string, self string, login LoginFunc) *Service {
	return &Service{
		Store: store,
		Home:  home,
		Env:   env,
		Self:  self,
		Login: login,
	}
}

func DefaultAISRoot(home string, env []string) string {
	if root := EnvValue(env, "AIS_HOME"); root != "" {
		return root
	}
	return filepath.Join(home, ".ais")
}

func NewDefaultService() (*Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	env := os.Environ()
	root := DefaultAISRoot(home, env)
	st, err := OpenStore(root)
	if err != nil {
		return nil, err
	}
	self, _ := os.Executable()
	svc := NewService(st, home, env, self, nil)
	svc.Login = svc.DefaultLogin(os.Stdin, os.Stdout, os.Stderr)
	return svc, nil
}

func (svc *Service) DefaultLogin(in io.Reader, out, errOut io.Writer) LoginFunc {
	return func(ctx context.Context, p Adapter, root string, env []string) error {
		self := svc.Self
		if self == "" {
			var err error
			self, err = os.Executable()
			if err != nil {
				return err
			}
		}
		native, err := FindNative(p.ID, EnvValue(env, "PATH"), self)
		if err != nil {
			return err
		}
		return p.Authenticate(ctx, native, env, in, out, errOut)
	}
}

func (svc *Service) CommitSelection(ctx context.Context, provider, name string) error {
	if name == "default" {
		if _, err := AdapterFor(provider); err != nil {
			return err
		}
		return svc.Store.Update(ctx, func(st *State) error {
			delete(st.Active, provider)
			return nil
		})
	}
	p, err := AdapterFor(provider)
	if err != nil {
		return err
	}
	if err = p.Supported(); err != nil {
		return err
	}
	if !ValidName(name) {
		return errors.New("invalid profile name")
	}
	return svc.Store.Update(ctx, func(st *State) error {
		prof, ok := st.Find(provider, name)
		if !ok {
			return errors.New("profile not found; run ais add")
		}
		if _, err := svc.Store.ProfileRoot(prof); err != nil {
			return err
		}
		st.Active[provider] = name
		return nil
	})
}

func (svc *Service) Rename(ctx context.Context, provider, oldName, newName string) error {
	if _, err := AdapterFor(provider); err != nil {
		return err
	}
	if !ValidName(oldName) || !ValidName(newName) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if oldName == newName {
		return errors.New("new profile name must differ from current name")
	}
	return svc.Store.Update(ctx, func(st *State) error {
		idx := -1
		for i, p := range st.Profiles {
			if p.Provider == provider && p.Name == oldName {
				idx = i
				break
			}
		}
		if idx < 0 {
			return errors.New("profile not found")
		}
		if _, exists := st.Find(provider, newName); exists {
			return errors.New("profile already exists")
		}
		oldProfile := st.Profiles[idx]
		root, err := svc.Store.ProfileRoot(oldProfile)
		if err != nil {
			return err
		}
		updated := Profile{Provider: provider, Name: newName, ID: oldProfile.ID}
		metadata, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if err := AtomicWrite(filepath.Join(root, ".ais-profile.json"), metadata); err != nil {
			return err
		}
		st.Profiles[idx].Name = newName
		if st.Active[provider] == oldName {
			st.Active[provider] = newName
		}
		return nil
	})
}

func (svc *Service) Remove(ctx context.Context, provider, name string) error {
	p, err := AdapterFor(provider)
	if err != nil {
		return err
	}
	if name == "default" {
		return svc.removeDefault(ctx, p)
	}
	if !ValidName(name) {
		return errors.New("invalid profile name")
	}
	return svc.Store.Update(ctx, func(st *State) error {
		if _, ok := st.Find(provider, name); !ok {
			return errors.New("profile not found")
		}
		remaining := make([]Profile, 0, len(st.Profiles)-1)
		for _, p := range st.Profiles {
			if p.Provider != provider || p.Name != name {
				remaining = append(remaining, p)
			}
		}
		st.Profiles = remaining
		if st.Active[provider] == name {
			delete(st.Active, provider)
		}
		return nil
	})
}

func (svc *Service) removeDefault(ctx context.Context, p Adapter) error {
	self := svc.Self
	if self == "" {
		var err error
		self, err = os.Executable()
		if err != nil {
			return err
		}
	}
	env, err := DefaultEnv(svc.Store, svc.Env, p)
	if err != nil {
		return err
	}
	native, err := FindNative(p.ID, EnvValue(env, "PATH"), self)
	if err != nil {
		return err
	}
	if err := p.Logout(ctx, native, env); err != nil {
		return err
	}
	if credPath := DefaultCredentialPath(svc.Store, svc.Home, env, p.ID); credPath != "" {
		if info, err := os.Lstat(credPath); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
			if err := os.Remove(credPath); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func (svc *Service) VerifyLinkedAccount(ctx context.Context, p Adapter, root, label string, noticeOut io.Writer) error {
	self := svc.Self
	if self == "" {
		var err error
		self, err = os.Executable()
		if err != nil {
			return err
		}
	}
	native, err := FindNative(p.ID, EnvValue(svc.Env, "PATH"), self)
	if err != nil {
		return err
	}
	if err := p.CheckVersion(ctx, native); err != nil {
		return err
	}
	effectiveRoot := root
	switch p.ID {
	case "agy":
		env, envErr := p.Environment(svc.Env, root)
		if envErr != nil {
			return envErr
		}
		credential, credErr := p.CredentialPath(root, env)
		if credErr != nil {
			return credErr
		}
		if credErr := p.CheckSettings(filepath.Dir(credential)); credErr != nil {
			return credErr
		}
	case "codex":
		resolved, _, linkErr := CodexDataRoot(root, svc.Store.Root)
		if linkErr != nil {
			return linkErr
		}
		effectiveRoot = resolved
	case "claude":
		resolved, _, linkErr := ClaudeDataRoot(root, svc.Store.Root)
		if linkErr != nil {
			return linkErr
		}
		effectiveRoot = resolved
	}
	env, err := p.Environment(svc.Env, effectiveRoot)
	if err != nil {
		return err
	}
	if !p.LoggedIn(ctx, native, env) {
		return fmt.Errorf("native %s account could not be verified; no profile was registered", p.ID)
	}
	if noticeOut != nil {
		if _, err := fmt.Fprintf(noticeOut, "Linking existing %s account %s without copying credentials.\n", p.ID, label); err != nil {
			return err
		}
	}
	return nil
}

func (svc *Service) AddOrLogin(ctx context.Context, p Adapter, name string, relogin bool, fromDir string, noticeOut io.Writer) error {
	if !ValidName(name) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if err := p.Supported(); err != nil {
		return err
	}
	st, err := svc.Store.Read()
	if err != nil {
		return err
	}
	old, exists := st.Find(p.ID, name)
	if relogin && !exists {
		return errors.New("profile not found")
	}
	if !relogin && exists {
		return errors.New("profile already exists; use ais login")
	}
	if fromDir != "" && p.ID != "codex" && p.ID != "agy" && p.ID != "claude" {
		return errors.New("--from linking is supported only for codex, claude and agy")
	}
	// Refuse credential overrides before creating a directory or starting OAuth.
	if _, err := p.Environment(svc.Env, "unused"); err != nil {
		return err
	}
	base := filepath.Join(svc.Store.Root, "profiles")
	if err := PrivateDir(base); err != nil {
		return err
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return err
	}
	fresh := Profile{Provider: p.ID, Name: name, ID: hex.EncodeToString(idBytes)}
	root := filepath.Join(base, fresh.ID)
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	metadata, err := json.Marshal(fresh)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, ".ais-profile.json"), metadata, 0600); err != nil {
		return err
	}
	linkedSlot := false
	if fromDir == "" && p.ID == "agy" && !relogin && AgySlotPattern.MatchString(name) {
		self := svc.Self
		if self == "" {
			var e error
			self, e = os.Executable()
			if e != nil {
				return e
			}
		}
		linkedSlot = CanLinkAgySlot(ScanInstalled(svc.Home, EnvValue(svc.Env, "PATH"), self), name)
	}
	linkedExternal := fromDir != "" && !relogin
	switch {
	case linkedExternal && p.ID == "agy":
		rel := fromDir
		if filepath.IsAbs(fromDir) {
			cleaned := CanonicalDir(fromDir)
			geminiBase := CanonicalDir(filepath.Join(svc.Home, ".gemini"))
			if filepath.Dir(cleaned) != geminiBase {
				return errors.New("agy link target must live directly inside ~/.gemini")
			}
			rel = filepath.Base(cleaned)
		}
		target := filepath.Join(svc.Home, ".gemini", rel)
		if _, ok := SafeExternalDir(target, true); !ok || PrivatePath(filepath.Join(target, "antigravity-oauth-token"), false) != nil {
			return errors.New("native agy directory is not a verified private file-backed account; no profile was registered")
		}
		if err := WriteAgyLinkDir(root, rel); err != nil {
			return err
		}
	case linkedExternal && p.ID == "codex":
		if err := WriteCodexLink(root, fromDir, svc.Store.Root); err != nil {
			return err
		}
	case linkedExternal && p.ID == "claude":
		if err := WriteClaudeLink(root, fromDir, svc.Store.Root); err != nil {
			return err
		}
	case linkedSlot:
		if err := WriteAgyLink(root, name); err != nil {
			return err
		}
	default:
		src := SourceRoot(svc.Env, svc.Home, p)
		if relogin {
			src, err = svc.Store.ProfileRoot(old)
			if err != nil {
				return err
			}
			switch p.ID {
			case "agy":
				src, _, err = AgyDataRoot(src, svc.Home)
				if err != nil {
					return err
				}
			case "codex":
				src, _, err = CodexDataRoot(src, svc.Store.Root)
				if err != nil {
					return err
				}
			case "claude":
				src, _, err = ClaudeDataRoot(src, svc.Store.Root)
				if err != nil {
					return err
				}
			}
		}
		if err := p.Seed(src, root); err != nil {
			return err
		}
		// Claude's default preferences reside beside ~/.claude; custom roots
		// keep .claude.json inside the root without linking account metadata.
		if p.ID == "claude" && !relogin && EnvValue(svc.Env, p.EnvKey) == "" {
			if err := SeedClaudePrefs(filepath.Join(svc.Home, ".claude.json"), filepath.Join(root, ".claude.json")); err != nil {
				return err
			}
		}
	}
	if err := p.CheckSettings(root); err != nil {
		return err
	}
	env, err := p.Environment(svc.Env, root)
	if err != nil {
		return err
	}
	if linkedSlot || linkedExternal {
		if err := svc.VerifyLinkedAccount(ctx, p, root, name, noticeOut); err != nil {
			return err
		}
	} else {
		if noticeOut != nil {
			if _, err := fmt.Fprintf(noticeOut, "Opening official %s login for %s. Existing sessions are unchanged.\n", p.ID, name); err != nil {
				return err
			}
		}
		if svc.Login == nil {
			return errors.New("login handler not configured")
		}
		if err = svc.Login(ctx, p, root, env); err != nil {
			return err
		}
	}
	return svc.Store.Update(ctx, func(current *State) error {
		now, found := current.Find(p.ID, name)
		if found != exists || (exists && now.ID != old.ID) {
			return errors.New("profile changed during login; retry (new login data retained safely)")
		}
		if relogin {
			for i, x := range current.Profiles {
				if x.Provider == p.ID && x.Name == name {
					current.Profiles[i] = fresh
				}
			}
		} else {
			current.Profiles = append(current.Profiles, fresh)
		}
		// Login never overrides a selection made concurrently in another terminal.
		if !exists && current.Active[p.ID] == "" && current.Revision == st.Revision {
			current.Active[p.ID] = name
		}
		return nil
	})
}

func (svc *Service) Inventory(filterProvider string) (State, AccountInventory, error) {
	st, err := svc.Store.Read()
	if err != nil {
		return State{}, AccountInventory{}, err
	}
	inv := CollectAccountInventory(svc.Store, svc.Home, svc.Env, svc.Self, st, filterProvider)
	return st, inv, nil
}

func (svc *Service) ProbeSingleUsage(ctx context.Context, provider, name string, kind AccountKind, dataDir string) ([]QuotaGroup, error) {
	switch provider {
	case "agy":
		p, _ := AdapterFor("agy")
		if err := p.Supported(); err != nil {
			return nil, err
		}
		native, err := FindNative("agy", EnvValue(svc.Env, "PATH"), svc.Self)
		if err != nil {
			return nil, err
		}
		if err := p.CheckVersion(ctx, native); err != nil {
			return nil, err
		}
		switch kind {
		case AccountDefault:
			cleanEnv, _ := DefaultEnv(svc.Store, svc.Env, p)
			if cleanEnv == nil {
				cleanEnv = StripEnvKeys(svc.Env, p.EnvKey, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE")
			}
			defaultDir := DefaultSourceRoot(svc.Store, svc.Env, svc.Home, p)
			return AgyUsageRoot(ctx, cleanEnv, p, native, defaultDir)
		case AccountUnlinked:
			if dataDir == "" {
				return nil, errors.New("missing unlinked directory")
			}
			return AgyUsageRoot(ctx, svc.Env, p, native, dataDir)
		default:
			st, err := svc.Store.Read()
			if err != nil {
				return nil, err
			}
			prof, ok := st.Find("agy", name)
			if !ok {
				return nil, errors.New("profile not found")
			}
			return AgyUsage(ctx, svc.Store, svc.Env, p, native, prof)
		}
	case "codex":
		p, _ := AdapterFor("codex")
		if err := p.Supported(); err != nil {
			return nil, err
		}
		native, err := FindNative("codex", EnvValue(svc.Env, "PATH"), svc.Self)
		if err != nil {
			return nil, err
		}
		var root string
		switch kind {
		case AccountDefault:
			root = DefaultSourceRoot(svc.Store, svc.Env, svc.Home, p)
		case AccountUnlinked:
			if dataDir == "" {
				return nil, errors.New("missing unlinked directory")
			}
			root = dataDir
		default:
			st, err := svc.Store.Read()
			if err != nil {
				return nil, err
			}
			prof, ok := st.Find("codex", name)
			if !ok {
				return nil, errors.New("profile not found")
			}
			profRoot, err := svc.Store.ProfileRoot(prof)
			if err != nil {
				return nil, err
			}
			resolved, _, err := CodexDataRoot(profRoot, svc.Store.Root)
			if err != nil {
				return nil, err
			}
			root = resolved
		}
		return CodexUsage(ctx, svc.Env, p, native, root)
	case "claude":
		p, _ := AdapterFor("claude")
		if err := p.Supported(); err != nil {
			return nil, err
		}
		var root string
		env := svc.Env
		switch kind {
		case AccountDefault:
			if cleanEnv, envErr := DefaultEnv(svc.Store, svc.Env, p); envErr == nil {
				env = cleanEnv
			} else {
				env = StripEnvKeys(svc.Env, p.EnvKey)
			}
			root = ""
		case AccountUnlinked:
			if dataDir == "" {
				return nil, errors.New("missing unlinked directory")
			}
			root = dataDir
		default:
			st, err := svc.Store.Read()
			if err != nil {
				return nil, err
			}
			prof, ok := st.Find("claude", name)
			if !ok {
				return nil, errors.New("profile not found")
			}
			profRoot, err := svc.Store.ProfileRoot(prof)
			if err != nil {
				return nil, err
			}
			resolved, _, err := ClaudeDataRoot(profRoot, svc.Store.Root)
			if err != nil {
				return nil, err
			}
			root = resolved
		}
		native, err := FindNative("claude", EnvValue(env, "PATH"), svc.Self)
		if err != nil {
			if snap, ok := ReadClaudeUsageSnapshot(ClaudeUsageSnapshotPath(root, svc.Store.Root)); ok && claudeSnapshotFresh(snap, time.Now().UTC()) {
				return snap.Groups, nil
			}
			return nil, err
		}
		return ClaudeUsage(ctx, env, p, native, root, svc.Store.Root)
	case "opencode":
		return nil, errors.New("usage check not supported by AIS for opencode")
	default:
		return nil, errors.New("unknown provider")
	}
}

// ResolveProfileEnv returns the native command environment for a registered profile
// or cleaned default environment when name is empty or "default".
func (svc *Service) ResolveProfileEnv(provider, name string) ([]string, error) {
	p, err := AdapterFor(provider)
	if err != nil {
		return nil, err
	}
	if name == "" || name == "default" {
		env, err := DefaultEnv(svc.Store, svc.Env, p)
		if err != nil {
			return nil, err
		}
		return env, nil
	}
	st, err := svc.Store.Read()
	if err != nil {
		return nil, err
	}
	prof, ok := st.Find(provider, name)
	if !ok {
		return nil, errors.New("profile not found")
	}
	root, err := svc.Store.ProfileRoot(prof)
	if err != nil {
		return nil, err
	}
	switch provider {
	case "agy":
		root, _, err = AgyDataRoot(root, svc.Home)
	case "codex":
		root, _, err = CodexDataRoot(root, svc.Store.Root)
	case "claude":
		root, _, err = ClaudeDataRoot(root, svc.Store.Root)
	}
	if err != nil {
		return nil, err
	}
	return p.Environment(svc.Env, root)
}

// ResolveEffectiveSelection returns the active profile name for provider in cwd
// using precedence: nearest .aisrc > global state.json > "default".
func (svc *Service) ResolveEffectiveSelection(provider, cwd string) (name, source string, err error) {
	if !KnownProvider(provider) {
		return "", "", errors.New("unknown provider")
	}
	st, err := svc.Store.Read()
	if err != nil {
		return "", "", err
	}
	if cfg, ok, rcErr := FindProjectConfig(cwd, svc.Home); rcErr != nil {
		return "", "", rcErr
	} else if ok {
		if pinned, has := cfg.Profiles[provider]; has {
			if pinned != "default" {
				if _, found := st.Find(provider, pinned); !found {
					return "", "", fmt.Errorf("profile %q from %s not found in AIS", pinned, cfg.Path)
				}
			}
			return pinned, ".aisrc", nil
		}
	}
	if active := st.Active[provider]; active != "" {
		return active, "global", nil
	}
	return "default", "default", nil
}

// ExecProvider resolves the selected or inherited managed root and replaces the process with native CLI.
func ExecProvider(ctx context.Context, s *Store, name, selectedName string, args, baseEnv []string, useInherited bool) error {
	p, err := AdapterFor(name)
	if err != nil {
		return err
	}
	var root string
	var pinnedFromRC string
	if useInherited {
		root, err = s.InheritedRoot(name, EnvValue(baseEnv, p.EnvKey))
		if err != nil {
			return err
		}
		if root == "" {
			if cwd, cwdErr := os.Getwd(); cwdErr == nil && cwd != "" {
				home := EnvValue(baseEnv, "HOME")
				if home == "" {
					home, _ = os.UserHomeDir()
				}
				if cfg, ok, rcErr := FindProjectConfig(cwd, home); rcErr != nil {
					return rcErr
				} else if ok {
					if pinned, has := cfg.Profiles[name]; has {
						selectedName = pinned
						pinnedFromRC = cfg.Path
					}
				}
			}
			if pinnedFromRC == "" {
				st, err := s.Read()
				if err != nil {
					return err
				}
				selectedName = st.Active[name]
			}
		}
	}
	if root == "" {
		if selectedName == "" || selectedName == "default" {
			env := baseEnv
			if !useInherited {
				var err error
				env, err = DefaultEnv(s, baseEnv, p)
				if err != nil {
					return err
				}
			}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			native, err := FindNative(name, EnvValue(env, "PATH"), self)
			if err != nil {
				return err
			}
			return ExecNative(native, args, env)
		}
		if err = p.Supported(); err != nil {
			return err
		}
		st, err := s.Read()
		if err != nil {
			return err
		}
		prof, ok := st.Find(name, selectedName)
		if !ok {
			if pinnedFromRC != "" {
				return fmt.Errorf("profile %q from %s not found in AIS", selectedName, pinnedFromRC)
			}
			return fmt.Errorf("selected profile missing")
		}
		root, err = s.ProfileRoot(prof)
		if err != nil {
			return err
		}
		switch name {
		case "codex":
			root, _, err = CodexDataRoot(root, s.Root)
			if err != nil {
				return err
			}
		case "claude":
			root, _, err = ClaudeDataRoot(root, s.Root)
			if err != nil {
				return err
			}
		}
	}
	if err := p.CheckSettings(root); err != nil {
		return err
	}
	env, err := p.Environment(baseEnv, root)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	native, err := FindNative(name, EnvValue(env, "PATH"), self)
	if err != nil {
		return err
	}
	if name == "agy" {
		if err := p.CheckVersion(ctx, native); err != nil {
			return err
		}
		credential, err := p.CredentialPath(root, env)
		if err != nil || PrivatePath(credential, false) != nil {
			return fmt.Errorf("antigravity profile credential unavailable or unsafe; run ais login agy <name>")
		}
		if filepath.Dir(credential) != root {
			if err := p.CheckSettings(filepath.Dir(credential)); err != nil {
				return err
			}
		}
		args, err = p.NativeArgs(root, env, args)
		if err != nil {
			return err
		}
	}
	return ExecNative(native, args, env)
}
