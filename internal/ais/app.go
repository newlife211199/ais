package ais

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const help = `AIS — AI Switch

  ais                       Select an account (arrow keys or number)
  ais add [provider name]    Add via official OAuth login
  ais add <p> <name> --from <dir>  Link an existing external account without copying tokens
  ais ls (or ais list)      List profiles and selection
  ais rename [provider old new]  Rename an account (alias: mv)
  ais rm [provider name]     Remove from selection; retain session data
  ais login [provider name] Reauthenticate in a new isolated directory
  ais doctor [--auth]        Offline diagnostics; optional native auth checks
  ais usage                  Read native quota for registered Antigravity accounts
  ais codex [name]           Select Codex account
  ais claude [name]          Select Claude account
  ais agy [name]             Select an Antigravity account (macOS agy 1.5.27)

  ais add agy agy2           Link an existing verified agy2 launcher without copying tokens

Use the name 'default' to return a provider to its original configuration.
Then continue using codex, claude or agy as usual (PATH integration required).
No auto-rotation. Existing sessions keep their account.
`

type app struct {
	s           *store
	home        string
	env         []string
	in          io.Reader
	out, errOut io.Writer
	login       func(context.Context, adapter, string, []string) error
	reader      *bufio.Reader
}

func (a *app) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.selectMenu(ctx, "")
	}
	switch args[0] {
	case "-h", "--help", "help":
		if _, err := fmt.Fprint(a.out, help); err != nil {
			return err
		}
		return nil
	case "--version":
		if _, err := fmt.Fprintln(a.out, "ais", Version); err != nil {
			return err
		}
		return nil
	case "ls", "list":
		if len(args) != 1 {
			return errors.New("usage: ais ls")
		}
		return a.list()
	case "doctor":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--auth") {
			return errors.New("usage: ais doctor [--auth]")
		}
		return a.doctor(ctx, len(args) == 2)
	case "usage":
		if len(args) != 1 {
			return errors.New("usage: ais usage")
		}
		return a.usage(ctx)
	case "add", "rm", "login":
		return a.accountCommand(ctx, args)
	case "rename", "mv":
		return a.renameCommand(ctx, args)
	case "codex", "claude", "agy":
		if len(args) > 2 {
			return errors.New("usage: ais <provider> [name]")
		}
		if len(args) == 1 {
			return a.selectMenu(ctx, args[0])
		}
		return a.selectProfile(ctx, args[0], args[1])
	default:
		return errors.New("unknown command; run ais --help")
	}
}
func (a *app) line(prompt string) (string, error) {
	if _, err := fmt.Fprint(a.errOut, prompt); err != nil {
		return "", err
	}
	if a.reader == nil {
		a.reader = bufio.NewReader(a.in)
	}
	line, err := a.reader.ReadString('\n')
	if err != nil {
		return "", errors.New("selection cancelled (input ended); use an explicit provider and profile name")
	}
	return strings.TrimSpace(line), nil
}

var errMenuCancelled = errors.New("menu cancelled")

func (a *app) choose(ctx context.Context, options []string) (int, error) {
	n, cancelled, err := a.chooseSimple(ctx, options)
	if cancelled {
		return 0, errMenuCancelled
	}
	return n, err
}
func (a *app) accountCommand(ctx context.Context, args []string) error {
	if len(args) != 1 && len(args) != 3 && !(args[0] == "add" && len(args) == 5 && args[3] == "--from") {
		return fmt.Errorf("usage: ais %s [provider name]", args[0])
	}
	var provider, name, fromDir string
	if len(args) == 5 {
		provider, name, fromDir = args[1], args[2], expandHomeRef(a.home, args[4])
	} else if len(args) == 3 {
		provider, name = args[1], args[2]
	} else if args[0] == "add" {
		providers := []string{"codex", "claude", "agy"}
		n, err := a.choose(ctx, providers)
		if err != nil {
			if errors.Is(err, errMenuCancelled) {
				return nil
			}
			return err
		}
		provider = providers[n]
		p, _ := adapterFor(provider)
		if err := p.supported(); err != nil {
			return err
		}
		st, err := a.s.read()
		if err != nil {
			return err
		}
		unlinked := a.unlinkedAccounts(st, provider)
		if len(unlinked) > 0 {
			options := make([]string, 0, len(unlinked)+1)
			for _, acc := range unlinked {
				options = append(options, fmt.Sprintf("Link existing: %s (%s)", acc.SuggestedName, acc.DataDir))
			}
			options = append(options, "Sign in new account (official OAuth)")
			choice, errChoice := a.choose(ctx, options)
			if errChoice != nil {
				if errors.Is(errChoice, errMenuCancelled) {
					return nil
				}
				return errChoice
			}
			if choice < len(unlinked) {
				acc := unlinked[choice]
				fromDir = acc.DataDir
				entered, errName := a.line(fmt.Sprintf("Profile name [%s]: ", acc.SuggestedName))
				if errName != nil {
					return errName
				}
				if entered == "" {
					name = acc.SuggestedName
				} else {
					name = entered
				}
			}
		}
		if name == "" && fromDir == "" {
			var errName error
			name, errName = a.line("Profile name (lowercase letters, numbers, - or _): ")
			if errName != nil {
				return errName
			}
		}
	} else {
		var cancelled bool
		var err error
		provider, name, cancelled, err = a.chooseExistingProfile(ctx)
		if err != nil || cancelled {
			return err
		}
	}
	p, err := adapterFor(provider)
	if err != nil {
		return err
	}
	if !validName(name) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if args[0] == "rm" {
		return a.remove(ctx, provider, name)
	}
	if err = p.supported(); err != nil {
		return err
	}
	return a.addOrLogin(ctx, p, name, args[0] == "login", fromDir)
}
func (a *app) verifyLinkedAccount(ctx context.Context, p adapter, root, label string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	native, err := findNative(p.id, envValue(a.env, "PATH"), self)
	if err != nil {
		return err
	}
	if err := p.checkVersion(ctx, native); err != nil {
		return err
	}
	effectiveRoot := root
	if p.id == "agy" {
		env, envErr := p.environment(a.env, root)
		if envErr != nil {
			return envErr
		}
		credential, credErr := p.credentialPath(root, env)
		if credErr != nil {
			return credErr
		}
		if credErr := p.checkSettings(filepath.Dir(credential)); credErr != nil {
			return credErr
		}
	} else if p.id == "codex" {
		resolved, _, linkErr := codexDataRoot(root, a.s.root)
		if linkErr != nil {
			return linkErr
		}
		effectiveRoot = resolved
	}
	env, err := p.environment(a.env, effectiveRoot)
	if err != nil {
		return err
	}
	if !p.loggedIn(ctx, native, env) {
		return fmt.Errorf("native %s account could not be verified; no profile was registered", p.id)
	}
	if _, err := fmt.Fprintf(a.errOut, "Linking existing %s account %s without copying credentials.\n", p.id, label); err != nil {
		return err
	}
	return nil
}
func (a *app) addOrLogin(ctx context.Context, p adapter, name string, relogin bool, fromDir string) error {
	st, err := a.s.read()
	if err != nil {
		return err
	}
	old, exists := st.find(p.id, name)
	if relogin && !exists {
		return errors.New("profile not found")
	}
	if !relogin && exists {
		return errors.New("profile already exists; use ais login")
	}
	if fromDir != "" && p.id != "codex" && p.id != "agy" {
		return errors.New("--from linking is supported only for codex and agy")
	}
	// Refuse credential overrides before creating a directory or starting OAuth.
	if _, err := p.environment(a.env, "unused"); err != nil {
		return err
	}
	base := filepath.Join(a.s.root, "profiles")
	if err := privateDir(base); err != nil {
		return err
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return err
	}
	fresh := profile{Provider: p.id, Name: name, ID: hex.EncodeToString(idBytes)}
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
	linkedSlot := fromDir == "" && p.id == "agy" && !relogin && agySlotPattern.MatchString(name)
	linkedExternal := fromDir != "" && !relogin
	switch {
	case linkedExternal && p.id == "agy":
		rel := fromDir
		if filepath.IsAbs(fromDir) {
			cleaned := canonicalDir(fromDir)
			geminiBase := canonicalDir(filepath.Join(a.home, ".gemini"))
			if filepath.Dir(cleaned) != geminiBase {
				return errors.New("agy link target must live directly inside ~/.gemini")
			}
			rel = filepath.Base(cleaned)
		}
		target := filepath.Join(a.home, ".gemini", rel)
		if _, ok := safeExternalDir(target, true); !ok || privatePath(filepath.Join(target, "antigravity-oauth-token"), false) != nil {
			return errors.New("native agy directory is not a verified private file-backed account; no profile was registered")
		}
		if err := writeAgyLinkDir(root, rel); err != nil {
			return err
		}
	case linkedExternal && p.id == "codex":
		if err := writeCodexLink(root, fromDir, a.s.root); err != nil {
			return err
		}
	case linkedSlot:
		self, e := os.Executable()
		if e != nil {
			return e
		}
		if !canLinkAgySlot(scanInstalled(a.home, envValue(a.env, "PATH"), self), name) {
			return errors.New("native agy launcher is not a verified file-backed account; no profile was registered")
		}
		if err := writeAgyLink(root, name); err != nil {
			return err
		}
	default:
		src := a.sourceRoot(p)
		if relogin {
			src, err = a.s.profileRoot(old)
			if err != nil {
				return err
			}
			switch p.id {
			case "agy":
				src, _, err = agyDataRoot(src, a.home)
				if err != nil {
					return err
				}
			case "codex":
				src, _, err = codexDataRoot(src, a.s.root)
				if err != nil {
					return err
				}
			}
		}
		if err := p.seed(src, root); err != nil {
			return err
		}
		// Claude's default preferences reside beside ~/.claude; custom roots
		// keep .claude.json inside the root without linking account metadata.
		if p.id == "claude" && !relogin && envValue(a.env, p.envKey) == "" {
			if err := seedClaudePrefs(filepath.Join(a.home, ".claude.json"), filepath.Join(root, ".claude.json")); err != nil {
				return err
			}
		}
	}
	if err := p.checkSettings(root); err != nil {
		return err
	}
	env, err := p.environment(a.env, root)
	if err != nil {
		return err
	}
	if linkedSlot || linkedExternal {
		if err := a.verifyLinkedAccount(ctx, p, root, name); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(a.errOut, "Opening official %s login for %s. Existing sessions are unchanged.\n", p.id, name); err != nil {
			return err
		}
		if err = a.login(ctx, p, root, env); err != nil {
			return err
		}
	}
	err = a.s.update(ctx, func(current *state) error {
		now, found := current.find(p.id, name)
		if found != exists || (exists && now.ID != old.ID) {
			return errors.New("profile changed during login; retry (new login data retained safely)")
		}
		if relogin {
			for i, x := range current.Profiles {
				if x.Provider == p.id && x.Name == name {
					current.Profiles[i] = fresh
				}
			}
		} else {
			current.Profiles = append(current.Profiles, fresh)
		}
		// Login never overrides a selection made concurrently in another terminal.
		if !exists && current.Active[p.id] == "" && current.Revision == st.Revision {
			current.Active[p.id] = name
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.out, "Saved %s / %s. Run ais %s %s to select, then %s.\n", p.id, name, p.id, name, p.id); err != nil {
		return err
	}
	return nil
}
func (a *app) sourceRoot(p adapter) string {
	if x := envValue(a.env, p.envKey); x != "" {
		return x
	}
	if p.id == "agy" {
		return filepath.Join(a.home, ".gemini", "antigravity-cli")
	}
	return filepath.Join(a.home, "."+p.id)
}
func (a *app) chooseExistingProfile(ctx context.Context) (string, string, bool, error) {
	st, err := a.s.read()
	if err != nil {
		return "", "", false, err
	}
	sortProfiles(st.Profiles)
	labels := make([]string, 0, len(st.Profiles))
	for _, p := range st.Profiles {
		labels = append(labels, p.Provider+" / "+p.Name)
	}
	n, err := a.choose(ctx, labels)
	if err != nil {
		if errors.Is(err, errMenuCancelled) {
			return "", "", true, nil
		}
		return "", "", false, err
	}
	return st.Profiles[n].Provider, st.Profiles[n].Name, false, nil
}
func (a *app) renameCommand(ctx context.Context, args []string) error {
	if len(args) != 1 && len(args) != 4 {
		return fmt.Errorf("usage: ais %s [provider old new]", args[0])
	}
	var provider, oldName, newName string
	if len(args) == 4 {
		provider, oldName, newName = args[1], args[2], args[3]
	} else {
		var cancelled bool
		var err error
		provider, oldName, cancelled, err = a.chooseExistingProfile(ctx)
		if err != nil || cancelled {
			return err
		}
		newName, err = a.line("New profile name (lowercase letters, numbers, - or _): ")
		if err != nil {
			return err
		}
	}
	return a.rename(ctx, provider, oldName, newName)
}
func (a *app) rename(ctx context.Context, provider, oldName, newName string) error {
	if _, err := adapterFor(provider); err != nil {
		return err
	}
	if !validName(oldName) || !validName(newName) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if oldName == newName {
		return errors.New("new profile name must differ from current name")
	}
	err := a.s.update(ctx, func(st *state) error {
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
		if _, exists := st.find(provider, newName); exists {
			return errors.New("profile already exists")
		}
		oldProfile := st.Profiles[idx]
		root, err := a.s.profileRoot(oldProfile)
		if err != nil {
			return err
		}
		updated := profile{Provider: provider, Name: newName, ID: oldProfile.ID}
		metadata, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if err := atomicWrite(filepath.Join(root, ".ais-profile.json"), metadata); err != nil {
			return err
		}
		st.Profiles[idx].Name = newName
		if st.Active[provider] == oldName {
			st.Active[provider] = newName
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.out, "Renamed %s / %s to %s.\n", provider, oldName, newName); err != nil {
		return err
	}
	return nil
}
func (a *app) remove(ctx context.Context, provider, name string) error {
	err := a.s.update(ctx, func(st *state) error {
		if _, ok := st.find(provider, name); !ok {
			return errors.New("profile not found")
		}
		remaining := make([]profile, 0, len(st.Profiles)-1)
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
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "Profile removed from AIS. Data and native credentials retained for running sessions. See README for offline cleanup."); err != nil {
		return err
	}
	return nil
}
func (a *app) selectProfile(ctx context.Context, provider, name string) error {
	if name == "default" {
		if err := a.s.update(ctx, func(st *state) error { delete(st.Active, provider); return nil }); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(a.out, "Original %s account restored for new sessions.\n", provider); err != nil {
			return err
		}
		return nil
	}
	p, err := adapterFor(provider)
	if err != nil {
		return err
	}
	if err = p.supported(); err != nil {
		return err
	}
	if !validName(name) {
		return errors.New("invalid profile name")
	}
	if err := a.s.update(ctx, func(st *state) error {
		profile, ok := st.find(provider, name)
		if !ok {
			return errors.New("profile not found; run ais add")
		}
		if _, err := a.s.profileRoot(profile); err != nil {
			return err
		}
		st.Active[provider] = name
		return nil
	}); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.out, "Selected %s for new %s sessions. Run %s.\n", name, provider, provider); err != nil {
		return err
	}
	return nil
}
func (a *app) selectMenu(ctx context.Context, provider string) error {
	if provider != "" {
		p, e := adapterFor(provider)
		if e != nil {
			return e
		}
		if e = p.supported(); e != nil {
			return e
		}
	}
	st, err := a.s.read()
	if err != nil {
		return err
	}
	sortProfiles(st.Profiles)
	choices := []profile{}
	matching := 0
	for _, p := range st.Profiles {
		if provider == "" || p.Provider == provider {
			matching++
		}
	}
	if matching == 0 {
		return errors.New("no profiles; run ais add")
	}
	providers := menuProviders
	if provider != "" {
		providers = []string{provider}
	}
	for _, id := range providers {
		group := []profile{}
		for _, p := range st.Profiles {
			if p.Provider == id {
				group = append(group, p)
			}
		}
		if len(group) == 0 {
			continue
		}
		choices = append(choices, group...)
		choices = append(choices, profile{Provider: id, Name: "default"})
	}
	n, cancelled, err := a.chooseAccount(ctx, choices, st.Active)
	if err != nil {
		return err
	}
	if cancelled {
		return nil
	}
	return a.selectProfile(ctx, choices[n].Provider, choices[n].Name)
}

var menuProviders = []string{"agy", "codex", "claude"}

func accountLabel(name string, active bool) string {
	if !active {
		return name
	}
	padding := 20 - len(name)
	if padding < 2 {
		padding = 2
	}
	return name + strings.Repeat(" ", padding) + "active"
}

func providerTitle(id string) string {
	switch id {
	case "agy":
		return "ANTIGRAVITY"
	case "codex":
		return "CODEX"
	case "claude":
		return "CLAUDE CODE"
	default:
		return strings.ToUpper(id)
	}
}
func sortProfiles(p []profile) {
	sort.Slice(p, func(i, j int) bool {
		if p[i].Provider != p[j].Provider {
			return p[i].Provider < p[j].Provider
		}
		return p[i].Name < p[j].Name
	})
}
func (a *app) list() error {
	st, err := a.s.read()
	if err != nil {
		return err
	}
	sortProfiles(st.Profiles)
	if len(st.Profiles) == 0 {
		if _, err := fmt.Fprintln(a.out, "No profiles. Run ais add."); err != nil {
			return err
		}
		return a.printInstalledSummary()
	}
	if _, err := fmt.Fprintf(a.out, "Accounts (%d)\n", len(st.Profiles)); err != nil {
		return err
	}
	for _, id := range menuProviders {
		group := []profile{}
		for _, p := range st.Profiles {
			if p.Provider == id {
				group = append(group, p)
			}
		}
		if len(group) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(a.out, "\n%s\n", providerTitle(id)); err != nil {
			return err
		}
		for _, p := range group {
			if _, err := fmt.Fprintf(a.out, "  %s\n", accountLabel(p.Name, st.Active[id] == p.Name)); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintln(a.out); err != nil {
		return err
	}
	return a.printInstalledSummary()
}
func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, _ := strings.Cut(env[i], "=")
		if k == key {
			return v
		}
	}
	return ""
}
