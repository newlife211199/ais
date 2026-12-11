package ais

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"strings"
)

func (a *app) syncCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: ais sync <provider> [<target>|--all] [--from <source>] [--only <assets>] [--force] [--dry-run] [--json]")
	}
	opts := core.SyncOptions{From: "default"}
	asJSON := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all":
			opts.All = true
		case arg == "--force":
			opts.Force = true
		case arg == "--dry-run":
			opts.DryRun = true
		case arg == "--json":
			asJSON = true
		case arg == "--from":
			if i+1 >= len(args) {
				return errors.New("missing value for --from")
			}
			i++
			opts.From = args[i]
		case strings.HasPrefix(arg, "--from="):
			opts.From = strings.TrimPrefix(arg, "--from=")
		case arg == "--only":
			if i+1 >= len(args) {
				return errors.New("missing value for --only")
			}
			i++
			opts.Only = append(opts.Only, strings.Split(args[i], ",")...)
		case strings.HasPrefix(arg, "--only="):
			opts.Only = append(opts.Only, strings.Split(strings.TrimPrefix(arg, "--only="), ",")...)
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown flag %q in ais sync", arg)
		case opts.Provider == "":
			opts.Provider = arg
		default:
			opts.Targets = append(opts.Targets, arg)
		}
	}
	if !core.KnownProvider(opts.Provider) {
		return errors.New("unknown provider; use codex, claude, agy or opencode")
	}
	rep, err := a.svc().SyncProfileAssets(ctx, opts)
	if err != nil {
		return err
	}
	if asJSON {
		if err := writeJSON(a, rep); err != nil {
			return err
		}
	} else {
		mode := "Synced"
		if rep.DryRun {
			mode = "Dry run"
		}
		if _, err := fmt.Fprintf(a.out, "%s %s assets from %s:\n", mode, rep.Provider, rep.From); err != nil {
			return err
		}
		for _, r := range rep.Results {
			if r.Error != "" {
				if _, err := fmt.Fprintf(a.out, "  %-16s error: %s\n", r.Target, r.Error); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(a.out, "  %-16s %d copied, %d overwritten, %d skipped\n", r.Target, len(r.Copied), len(r.Overwritten), len(r.Skipped)); err != nil {
				return err
			}
		}
	}
	for _, r := range rep.Results {
		if r.Error != "" && !strings.HasPrefix(r.Error, "skipped linked external account") {
			return errors.New("one or more sync targets failed")
		}
	}
	return nil
}
