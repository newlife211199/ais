package ais

import (
	"ais/core"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const help = `AIS — AI Switch

  ais                       Select an account and launch its CLI
  ais add [provider name]    Add via official OAuth login
  ais add <p> <name> --from <dir>  Link an existing external account without copying tokens
  ais ls [--json]           List profiles and selection (alias: list)
  ais rename [provider old new]  Rename an account (alias: mv)
  ais rm [provider name]     Remove from selection; retain session data
  ais login [provider name] Reauthenticate in a new isolated directory
  ais doctor [--auth] [--json]  Offline diagnostics; optional native auth checks
  ais usage [--json]        Read native quota for Antigravity, Codex, and Claude accounts
  ais gc [--yes] [--logout] [--json]  Inspect or clean retained profile roots
  ais current [provider] [--json]  Print active profile name for prompt/scripts
  ais run <provider> <name> [-- ...]  Run CLI once with profile without changing global state
  ais env <provider> [name] [--json]  Print shell environment exports for a profile
  ais pin <provider> <name>  Pin profile in ./.aisrc for this project directory
  ais unpin <provider>       Remove provider pin from ./.aisrc
  ais sync <provider> [<target>|--all] [--from <src>] [--only <assets>] [--force] [--dry-run] [--json]
  ais completion <zsh|bash> Generate shell completion script
  ais codex [name|--best]    Select Codex account (or --best for highest quota)
  ais claude [name|--best]   Select Claude account (or --best for highest quota)
  ais agy [name|--best]      Select Antigravity account (macOS agy >= 1.5.27; or --best)

  ais add agy agy2           Link an existing verified agy2 launcher without copying tokens

Use the name 'default' to return a provider to its original configuration.
Then continue using codex, claude or agy as usual (PATH integration required).
No auto-rotation. Existing sessions keep their account.
`

type app struct {
	s           *core.Store
	home        string
	env         []string
	self        string
	cwd         string
	in          io.Reader
	out, errOut io.Writer
	login       func(context.Context, core.Adapter, string, []string) error
	launch      func(context.Context, string, string) error
	runExec     func(context.Context, string, string, []string) error
	reader      *bufio.Reader
}

func (a *app) selfPath() string {
	if a.self != "" {
		return a.self
	}
	exe, _ := os.Executable()
	return exe
}

func (a *app) svc() *core.Service {
	return core.NewService(a.s, a.home, a.env, a.selfPath(), a.login)
}

func (a *app) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.selectMenu(ctx, "")
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, err := fmt.Fprint(a.out, help)
		return err
	case "--version":
		_, err := fmt.Fprintln(a.out, "ais", Version)
		return err
	case "ls", "list":
		if len(args) == 2 && args[1] == "--json" {
			return a.listJSON()
		}
		if len(args) != 1 {
			return errors.New("usage: ais ls [--json]")
		}
		return a.list()
	case "doctor":
		auth, asJSON := false, false
		for _, arg := range args[1:] {
			switch arg {
			case "--auth":
				auth = true
			case "--json":
				asJSON = true
			default:
				return errors.New("usage: ais doctor [--auth] [--json]")
			}
		}
		return a.doctor(ctx, auth, asJSON)
	case "usage":
		if len(args) == 2 && args[1] == "--json" {
			return a.usageJSONReport(ctx)
		}
		if len(args) != 1 {
			return errors.New("usage: ais usage [--json]")
		}
		return a.usage(ctx)
	case "current":
		return a.currentCommand(args[1:])
	case "run":
		return a.runCommand(ctx, args[1:])
	case "env":
		return a.envCommand(args[1:])
	case "pin":
		return a.pinCommand(args[1:])
	case "unpin":
		return a.unpinCommand(args[1:])
	case "sync":
		return a.syncCommand(ctx, args[1:])
	case "completion":
		return a.completionCommand(args[1:])
	case "__complete":
		return a.completeProfilesCommand(args[1:])
	case "__claude-statusline":
		return a.claudeStatusLineCommand()
	case "gc":
		return a.gcCommand(ctx, args[1:])
	case "add", "rm", "login":
		return a.accountCommand(ctx, args)
	case "rename", "mv":
		return a.renameCommand(ctx, args)
	case "codex", "claude", "agy", "opencode":
		if len(args) > 2 {
			return errors.New("usage: ais <provider> [name|--best]")
		}
		if len(args) == 1 {
			return a.selectMenu(ctx, args[0])
		}
		if args[1] == "--best" {
			return a.selectBestProfile(ctx, args[0])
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
	_, err := a.accountCommandResult(ctx, args)
	return err
}

func (a *app) chooseProvider(ctx context.Context) (string, bool, error) {
	providers := []string{"codex", "claude", "agy", "opencode"}
	n, err := a.choose(ctx, providers)
	if err != nil {
		if errors.Is(err, errMenuCancelled) {
			return "", true, nil
		}
		return "", false, err
	}
	provider := providers[n]
	p, _ := core.AdapterFor(provider)
	if err := p.Supported(); err != nil {
		return "", false, err
	}
	return provider, false, nil
}

func (a *app) promptLinkName(suggested string) (string, error) {
	entered, err := a.line(fmt.Sprintf("Profile name [%s]: ", suggested))
	if err != nil {
		return "", err
	}
	if entered == "" {
		return suggested, nil
	}
	return entered, nil
}

func (a *app) promptNewName() (string, error) {
	return a.line("Profile name (lowercase letters, numbers, - or _): ")
}

func (a *app) chooseAddTarget(ctx context.Context) (provider, name, fromDir string, cancelled bool, err error) {
	provider, cancelled, err = a.chooseProvider(ctx)
	if err != nil || cancelled {
		return "", "", "", cancelled, err
	}
	st, err := a.s.Read()
	if err != nil {
		return "", "", "", false, err
	}
	unlinked := core.UnlinkedAccounts(a.s, a.home, a.env, a.selfPath(), st, provider)
	if len(unlinked) > 0 {
		options := make([]string, 0, len(unlinked)+1)
		for _, acc := range unlinked {
			label := fmt.Sprintf("Link existing: %s (%s)", acc.SuggestedName, acc.DataDir)
			if acc.Email != "" {
				label = fmt.Sprintf("Link existing: %s · %s (%s)", acc.SuggestedName, acc.Email, acc.DataDir)
			}
			options = append(options, label)
		}
		options = append(options, "Sign in new account (official OAuth)")
		choice, errChoice := a.choose(ctx, options)
		if errChoice != nil {
			if errors.Is(errChoice, errMenuCancelled) {
				return "", "", "", true, nil
			}
			return "", "", "", false, errChoice
		}
		if choice < len(unlinked) {
			acc := unlinked[choice]
			name, errName := a.promptLinkName(acc.SuggestedName)
			if errName != nil {
				return "", "", "", false, errName
			}
			return provider, name, acc.DataDir, false, nil
		}
	}
	name, errName := a.promptNewName()
	if errName != nil {
		return "", "", "", false, errName
	}
	return provider, name, "", false, nil
}

func (a *app) chooseLoginTarget(ctx context.Context) (provider, name, fromDir string, relogin, cancelled bool, err error) {
	st, err := a.s.Read()
	if err != nil {
		return "", "", "", false, false, err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	registered := inv.AllRegistered()
	unlinked := inv.AllUnlinked()
	options := make([]string, 0, len(registered)+len(unlinked)+1)
	for _, entry := range registered {
		label := fmt.Sprintf("Re-login: %s / %s", entry.Provider, entry.Name)
		if entry.Email != "" {
			label += " · " + entry.Email
		}
		options = append(options, label)
	}
	for _, entry := range unlinked {
		label := fmt.Sprintf("Link existing: %s / %s (%s)", entry.Provider, entry.Name, entry.DataDir)
		if entry.Email != "" {
			label = fmt.Sprintf("Link existing: %s / %s · %s (%s)", entry.Provider, entry.Name, entry.Email, entry.DataDir)
		}
		options = append(options, label)
	}
	options = append(options, "Sign in new account (official OAuth)")

	choice, cancelled, err := a.chooseSimpleWithTitle(ctx, "AIS  Login / Add account", options)
	if err != nil || cancelled {
		return "", "", "", false, cancelled, err
	}
	if choice < len(registered) {
		entry := registered[choice]
		return entry.Provider, entry.Name, "", true, false, nil
	}
	if choice < len(registered)+len(unlinked) {
		entry := unlinked[choice-len(registered)]
		p, errAdapter := core.AdapterFor(entry.Provider)
		if errAdapter != nil {
			return "", "", "", false, false, errAdapter
		}
		if errSup := p.Supported(); errSup != nil {
			return "", "", "", false, false, errSup
		}
		name, errName := a.promptLinkName(entry.Name)
		if errName != nil {
			return "", "", "", false, false, errName
		}
		return entry.Provider, name, entry.DataDir, false, false, nil
	}
	provider, cancelled, err = a.chooseProvider(ctx)
	if err != nil || cancelled {
		return "", "", "", false, cancelled, err
	}
	name, err = a.promptNewName()
	if err != nil {
		return "", "", "", false, false, err
	}
	return provider, name, "", false, false, nil
}

func (a *app) accountCommandResult(ctx context.Context, args []string) (bool, error) {
	if len(args) != 1 && len(args) != 3 && (args[0] != "add" || len(args) != 5 || args[3] != "--from") {
		return false, fmt.Errorf("usage: ais %s [provider name]", args[0])
	}
	var provider, name, fromDir string
	relogin := args[0] == "login"
	switch {
	case len(args) == 5:
		provider, name, fromDir = args[1], args[2], core.ExpandHomeRef(a.home, args[4])
	case len(args) == 3:
		provider, name = args[1], args[2]
	case args[0] == "add":
		var cancelled bool
		var err error
		provider, name, fromDir, cancelled, err = a.chooseAddTarget(ctx)
		if err != nil || cancelled {
			return false, err
		}
	case args[0] == "login":
		var cancelled bool
		var err error
		provider, name, fromDir, relogin, cancelled, err = a.chooseLoginTarget(ctx)
		if err != nil || cancelled {
			return false, err
		}
	case args[0] == "rm":
		var cancelled bool
		var err error
		provider, name, cancelled, err = a.chooseRemoveTarget(ctx)
		if err != nil || cancelled {
			return false, err
		}
	default:
		var cancelled bool
		var err error
		provider, name, cancelled, err = a.chooseExistingProfile(ctx)
		if err != nil || cancelled {
			return false, err
		}
	}
	p, err := core.AdapterFor(provider)
	if err != nil {
		return false, err
	}
	if args[0] == "rm" {
		if name != "default" && !core.ValidName(name) {
			return false, errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
		}
		return true, a.remove(ctx, provider, name)
	}
	if !core.ValidName(name) {
		return false, errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if err = p.Supported(); err != nil {
		return false, err
	}
	return true, a.addOrLogin(ctx, p, name, relogin, fromDir)
}

func (a *app) addOrLogin(ctx context.Context, p core.Adapter, name string, relogin bool, fromDir string) error {
	if err := a.svc().AddOrLogin(ctx, p, name, relogin, fromDir, a.errOut); err != nil {
		return err
	}
	_, err := fmt.Fprintf(a.out, "Saved %s / %s. Run ais %s %s to select, then %s.\n", p.ID, name, p.ID, name, p.ID)
	return err
}

func (a *app) chooseExistingProfile(ctx context.Context) (string, string, bool, error) {
	st, err := a.s.Read()
	if err != nil {
		return "", "", false, err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	registered := inv.AllRegistered()
	labels := make([]string, 0, len(registered))
	for _, entry := range registered {
		label := entry.Provider + " / " + entry.Name
		if entry.Email != "" {
			label += " · " + entry.Email
		}
		labels = append(labels, label)
	}
	n, err := a.choose(ctx, labels)
	if err != nil {
		if errors.Is(err, errMenuCancelled) {
			return "", "", true, nil
		}
		return "", "", false, err
	}
	return registered[n].Provider, registered[n].Name, false, nil
}

type removeTarget struct {
	provider string
	name     string
	label    string
}

func (a *app) chooseRemoveTarget(ctx context.Context) (string, string, bool, error) {
	st, err := a.s.Read()
	if err != nil {
		return "", "", false, err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	var targets []removeTarget
	for _, g := range inv.Groups {
		for _, entry := range g.Registered {
			label := entry.Provider + " / " + entry.Name
			if entry.Email != "" {
				label += " · " + entry.Email
			}
			targets = append(targets, removeTarget{
				provider: entry.Provider,
				name:     entry.Name,
				label:    label,
			})
		}
		if core.HasDefaultAccountCredential(a.s, a.home, a.env, g.Provider, g.Default) {
			email := ""
			if g.Default != nil {
				email = g.Default.Email
			} else if p, err := core.AdapterFor(g.Provider); err == nil {
				cleanEnv, err := core.DefaultEnv(a.s, a.env, p)
				if err != nil {
					cleanEnv = core.StripEnvKeys(a.env, p.EnvKey)
				}
				email = core.ResolveAccountIdentity(cleanEnv, a.home, g.Provider, core.SourceRoot(cleanEnv, a.home, p), true)
			}
			label := g.Provider + " / Original CLI"
			if email != "" {
				label += " · " + email
			}
			label += " (logout native)"
			targets = append(targets, removeTarget{
				provider: g.Provider,
				name:     "default",
				label:    label,
			})
		}
	}
	labels := make([]string, len(targets))
	for i, target := range targets {
		labels[i] = target.label
	}
	n, cancelled, err := a.chooseSimpleWithTitle(ctx, "AIS  Remove account", labels)
	if err != nil || cancelled {
		return "", "", cancelled, err
	}
	return targets[n].provider, targets[n].name, false, nil
}

func (a *app) renameCommand(ctx context.Context, args []string) error {
	_, err := a.renameCommandResult(ctx, args)
	return err
}

func (a *app) renameCommandResult(ctx context.Context, args []string) (bool, error) {
	if len(args) != 1 && len(args) != 4 {
		return false, fmt.Errorf("usage: ais %s [provider old new]", args[0])
	}
	var provider, oldName, newName string
	if len(args) == 4 {
		provider, oldName, newName = args[1], args[2], args[3]
	} else {
		var cancelled bool
		var err error
		provider, oldName, cancelled, err = a.chooseExistingProfile(ctx)
		if err != nil || cancelled {
			return false, err
		}
		newName, err = a.line("New profile name (lowercase letters, numbers, - or _): ")
		if err != nil {
			return false, err
		}
	}
	return true, a.rename(ctx, provider, oldName, newName)
}

func (a *app) rename(ctx context.Context, provider, oldName, newName string) error {
	if err := a.svc().Rename(ctx, provider, oldName, newName); err != nil {
		return err
	}
	_, err := fmt.Fprintf(a.out, "Renamed %s / %s to %s.\n", provider, oldName, newName)
	return err
}

func (a *app) remove(ctx context.Context, provider, name string) error {
	if err := a.svc().Remove(ctx, provider, name); err != nil {
		return err
	}
	if name == "default" {
		_, err := fmt.Fprintf(a.out, "Logged out Original CLI for %s and cleared native credentials.\n", provider)
		return err
	}
	_, err := fmt.Fprintln(a.out, "Profile removed from AIS. Data and native credentials retained for running sessions. See README for offline cleanup.")
	return err
}

func (a *app) commitSelection(ctx context.Context, provider, name string) error {
	return a.svc().CommitSelection(ctx, provider, name)
}

func (a *app) printSelection(provider, name string) error {
	if name == "default" {
		_, err := fmt.Fprintf(a.out, "Original %s account restored for new sessions.\n", provider)
		return err
	}
	_, err := fmt.Fprintf(a.out, "Selected %s for new %s sessions. Run %s.\n", name, provider, provider)
	return err
}

func (a *app) selectProfile(ctx context.Context, provider, name string) error {
	if err := a.commitSelection(ctx, provider, name); err != nil {
		return err
	}
	return a.printSelection(provider, name)
}

func (a *app) selectBestProfile(ctx context.Context, provider string) error {
	if provider != "agy" && provider != "codex" && provider != "claude" {
		return fmt.Errorf("best-quota selection is not supported for %s (no native usage adapter)", provider)
	}
	p, err := core.AdapterFor(provider)
	if err != nil {
		return err
	}
	if err := p.Supported(); err != nil {
		return err
	}
	st, err := a.s.Read()
	if err != nil {
		return err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, provider)
	group := inv.Group(provider)
	var targets []core.UsageTarget
	switch provider {
	case "agy":
		targets = core.AgyUsageTargets(ctx, a.s, a.env, a.selfPath(), group)
	case "codex":
		targets = core.CodexUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, group)
	case "claude":
		targets = core.ClaudeUsageTargets(ctx, a.s, a.home, a.env, a.selfPath(), st, group)
	}
	quotas := core.ProbeTargetsQuotas(ctx, targets)
	best, ok := core.SelectBestAccount(provider, group, quotas)
	if !ok {
		return errors.New("no valid quota data available to select best account")
	}
	if err := a.commitSelection(ctx, provider, best.Name); err != nil {
		return err
	}
	label := best.Name
	if label == "default" {
		label = "Original CLI"
	}
	_, err = fmt.Fprintf(a.out, "Selected %s for new %s sessions (5h %.1f%%, week %.1f%%). Run %s.\n", label, provider, best.Min5h*100, best.MinWeek*100, provider)
	return err
}

var mainMenuActions = []menuAction{
	{key: 'u', label: "Check usage"},
	{key: 'a', label: "Add account"},
	{key: 'm', label: "Manage accounts"},
}

func (a *app) selectMenu(ctx context.Context, provider string) error {
	if provider != "" {
		p, e := core.AdapterFor(provider)
		if e != nil {
			return e
		}
		if e = p.Supported(); e != nil {
			return e
		}
	}
	var actions []menuAction
	hotkeys := []byte{'u'}
	hotkeyFooter := "u usage"
	if provider == "" {
		actions = mainMenuActions
		hotkeys = []byte{'u', 'a', 'm'}
		hotkeyFooter = "u usage  a add  m manage"
	}
	for {
		st, err := a.s.Read()
		if err != nil {
			return err
		}
		inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, provider)
		choices := inv.MenuChoices()
		if provider != "" && len(choices) == 0 {
			return errors.New("no profiles; run ais add")
		}
		outcome, err := a.chooseAccountOrAction(ctx, choices, inv.IdentityMap(), actions, st.Active, hotkeys, hotkeyFooter)
		if err != nil {
			return err
		}
		if outcome.cancelled {
			return nil
		}
		if outcome.hotkey == 0 && outcome.index >= len(choices) {
			outcome.hotkey = actions[outcome.index-len(choices)].key
		}
		switch outcome.hotkey {
		case 'u':
			quit, err := a.interactiveUsage(ctx)
			if err != nil {
				return err
			}
			if quit {
				return nil
			}
			continue
		case 'a':
			_, quit, err := a.runMenuAction(ctx, func() (bool, error) {
				return a.accountCommandResult(ctx, []string{"add"})
			})
			if err != nil {
				return err
			}
			if quit {
				return nil
			}
			continue
		case 'm':
			quit, err := a.manageMenu(ctx)
			if err != nil {
				return err
			}
			if quit {
				return nil
			}
			continue
		}
		chosen := choices[outcome.index]
		if err := a.commitSelection(ctx, chosen.Provider, chosen.Name); err != nil {
			return err
		}
		if a.launch != nil {
			label := chosen.Name
			if label == "default" {
				label = "Original CLI"
			}
			if _, err := fmt.Fprintf(a.errOut, "Starting %s (%s)...\n", chosen.Provider, label); err != nil {
				return err
			}
			return a.launch(ctx, chosen.Provider, chosen.Name)
		}
		return a.printSelection(chosen.Provider, chosen.Name)
	}
}

func (a *app) interactiveUsage(ctx context.Context) (bool, error) {
	for {
		if _, err := a.usageReport(ctx); err != nil {
			return false, err
		}
		next, err := a.waitPostAction(ctx, true)
		if err != nil {
			return false, err
		}
		switch next {
		case "refresh":
			continue
		case "quit":
			return true, nil
		default:
			return false, nil
		}
	}
}

func (a *app) runMenuAction(ctx context.Context, fn func() (bool, error)) (bool, bool, error) {
	completed, actionErr := fn()
	if actionErr != nil {
		if _, writeErr := fmt.Fprintf(a.errOut, "ais: %v\n", actionErr); writeErr != nil {
			return false, false, writeErr
		}
		completed = true
	}
	if !completed {
		return false, false, nil
	}
	next, err := a.waitPostAction(ctx, false)
	if err != nil {
		return true, false, err
	}
	return true, next == "quit", nil
}

func (a *app) manageMenu(ctx context.Context) (bool, error) {
	options := []string{
		"Add account",
		"Rename account",
		"Login / Re-login account",
		"Remove account",
		"Doctor (diagnostics)",
		"Back",
	}
	for {
		n, cancelled, err := a.chooseSimple(ctx, options)
		if err != nil {
			return false, err
		}
		if cancelled || n == len(options)-1 {
			return false, nil
		}
		var completed, quit bool
		switch n {
		case 0:
			completed, quit, err = a.runMenuAction(ctx, func() (bool, error) {
				return a.accountCommandResult(ctx, []string{"add"})
			})
		case 1:
			completed, quit, err = a.runMenuAction(ctx, func() (bool, error) {
				return a.renameCommandResult(ctx, []string{"rename"})
			})
		case 2:
			completed, quit, err = a.runMenuAction(ctx, func() (bool, error) {
				return a.accountCommandResult(ctx, []string{"login"})
			})
		case 3:
			completed, quit, err = a.runMenuAction(ctx, func() (bool, error) {
				return a.accountCommandResult(ctx, []string{"rm"})
			})
		case 4:
			completed, quit, err = a.runMenuAction(ctx, func() (bool, error) {
				return true, a.doctor(ctx, false, false)
			})
		}
		if err != nil {
			return false, err
		}
		if quit {
			return true, nil
		}
		if completed {
			return false, nil
		}
	}
}

func (a *app) list() error {
	st, err := a.s.Read()
	if err != nil {
		return err
	}
	inv := core.CollectAccountInventory(a.s, a.home, a.env, a.selfPath(), st, "")
	unlinkedCount := 0
	for _, g := range inv.Groups {
		unlinkedCount += len(g.VisibleUnlinked())
	}
	if inv.RegisteredCount == 0 && unlinkedCount == 0 {
		if _, err := fmt.Fprintln(a.out, "No profiles. Run ais login."); err != nil {
			return err
		}
		return a.printInstalledSummary()
	}
	if unlinkedCount > 0 {
		if _, err := fmt.Fprintf(a.out, "Accounts (%d)  ·  %d unlinked\n", inv.RegisteredCount, unlinkedCount); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintf(a.out, "Accounts (%d)\n", inv.RegisteredCount); err != nil {
			return err
		}
	}
	var names, emails []string
	for _, g := range inv.Groups {
		visibleUnlinked := g.VisibleUnlinked()
		if len(g.Registered) == 0 && len(visibleUnlinked) == 0 {
			continue
		}
		for _, entry := range g.Registered {
			names = append(names, entry.Name)
			emails = append(emails, entry.Email)
		}
		if g.Default != nil {
			names = append(names, "Original CLI")
			emails = append(emails, g.Default.Email)
		}
		for _, entry := range visibleUnlinked {
			name := entry.Name
			if entry.IsDefaultDir {
				name = "Original CLI"
			}
			names = append(names, name)
			emails = append(emails, entry.Email)
		}
	}
	hasEmails, nameCol, emailCol := accountColumnWidths(names, emails)
	for _, g := range inv.Groups {
		visibleUnlinked := g.VisibleUnlinked()
		if len(g.Registered) == 0 && len(visibleUnlinked) == 0 {
			continue
		}
		if _, err := fmt.Fprintf(a.out, "\n%s\n", core.ProviderTitle(g.Provider)); err != nil {
			return err
		}
		for _, entry := range g.Registered {
			status := ""
			if entry.Active {
				status = "active"
			}
			if _, err := fmt.Fprintf(a.out, "  %s\n", formatAccountColumns(entry.Name, entry.Email, status, hasEmails, nameCol, emailCol, false)); err != nil {
				return err
			}
		}
		if g.Default != nil {
			status := ""
			if g.Default.Active {
				status = "active"
			}
			if _, err := fmt.Fprintf(a.out, "  %s\n", formatAccountColumns("Original CLI", g.Default.Email, status, hasEmails, nameCol, emailCol, false)); err != nil {
				return err
			}
		}
		for _, entry := range visibleUnlinked {
			name := entry.Name
			if entry.IsDefaultDir {
				name = "Original CLI"
			}
			status := "unlinked"
			if entry.Source != "" {
				status += " (" + entry.Source + ")"
			}
			if _, err := fmt.Fprintf(a.out, "  %s\n", formatAccountColumns(name, entry.Email, status, hasEmails, nameCol, emailCol, false)); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintln(a.out); err != nil {
		return err
	}
	return a.printInstalledSummary()
}

func (a *app) installed() []core.DiscoveredAI {
	return core.ScanInstalled(a.home, core.EnvValue(a.env, "PATH"), a.selfPath())
}

func (a *app) printInstalledSummary() error {
	_, err := fmt.Fprintf(a.out, "Detected AI: %d known installations. Details: ais doctor.\n", len(a.installed()))
	return err
}
