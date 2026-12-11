package ais

import (
	"ais/core"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func (a *app) gcCommand(ctx context.Context, args []string) error {
	opts := core.GCOptions{DryRun: true}
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--yes", "-y":
			opts.DryRun = false
		case "--logout":
			opts.Logout = true
		case "--json":
			asJSON = true
		default:
			return errors.New("usage: ais gc [--yes|-y] [--logout] [--json]")
		}
	}
	rep, err := a.svc().PruneRetainedRoots(ctx, opts)
	if err != nil {
		return err
	}
	if asJSON {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(a.out, string(b)); err != nil {
			return err
		}
	} else if err := a.printGCReport(rep); err != nil {
		return err
	}
	if len(rep.Errors) > 0 {
		return errors.New("some retained roots could not be cleaned")
	}
	return nil
}

func (a *app) printGCReport(rep core.GCReport) error {
	if rep.TotalCount == 0 {
		_, err := fmt.Fprintln(a.out, "No retained profile roots found.")
		return err
	}
	if rep.DryRun {
		if _, err := fmt.Fprintf(a.out, "Retained profile roots (%d, %s):\n", rep.TotalCount, formatByteSize(rep.TotalBytes)); err != nil {
			return err
		}
		for _, r := range rep.Roots {
			label := "unknown"
			if r.Provider != "" && r.Name != "" {
				label = r.Provider + " / " + r.Name
			}
			kind := "managed"
			if r.Linked {
				kind = "linked"
			}
			extra := ""
			if r.UnsafeError != "" {
				extra = " [unsafe: " + r.UnsafeError + "]"
			}
			if _, err := fmt.Fprintf(a.out, "  %s  %-22s %-8s %8s%s\n", r.ID, label, kind, formatByteSize(r.SizeBytes), extra); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintln(a.out, "Dry run only. Run 'ais gc --yes' to delete retained directories (add --logout for managed profiles).")
		return err
	}
	if _, err := fmt.Fprintf(a.out, "Removed %d of %d retained root(s) (%s freed).\n", rep.DeletedCount, rep.TotalCount, formatByteSize(rep.FreedBytes)); err != nil {
		return err
	}
	for _, msg := range rep.Errors {
		if _, err := fmt.Fprintf(a.errOut, "ais gc: %s\n", strings.TrimSpace(msg)); err != nil {
			return err
		}
	}
	return nil
}

func formatByteSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
