package ais

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"strings"
)

func (a *app) doctor(ctx context.Context, auth, asJSON bool) error {
	rep, err := core.BuildDoctorReport(ctx, a.s, a.home, a.env, a.selfPath(), auth)
	if err != nil {
		return err
	}
	if asJSON {
		if err := writeJSON(a, rep); err != nil {
			return err
		}
		if rep.Problems > 0 {
			return errors.New("doctor found issues; see diagnostics above")
		}
		return nil
	}
	if _, err := fmt.Fprintln(a.out, "AIS", Version, "—", rep.Platform); err != nil {
		return err
	}
	for _, line := range rep.Lines {
		if line.Level == "WARN" || line.Level == "FAIL" {
			if _, err := fmt.Fprintln(a.out, line.Level, line.Message); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(a.out, "%s %s\n", line.Level, line.Message); err != nil {
			return err
		}
	}
	if err := a.printInstalledFromReport(rep); err != nil {
		return err
	}
	if rep.Problems > 0 {
		return errors.New("doctor found issues; see diagnostics above")
	}
	return nil
}

func (a *app) printInstalledFromReport(rep core.DoctorReport) error {
	st, err := a.s.Read()
	if err != nil {
		return err
	}
	registered := map[string]bool{}
	for _, prof := range st.Profiles {
		if prof.Provider != "agy" {
			continue
		}
		registered[prof.Name] = true
		if root, err := a.s.ProfileRoot(prof); err == nil {
			if _, linkedDir, err := core.AgyDataRoot(root, a.home); err == nil && linkedDir != "" {
				registered["agy"+strings.TrimPrefix(linkedDir, "antigravity-cli-")] = true
			}
		}
	}
	if _, err := fmt.Fprintf(a.out, "Installed AI detected (%d; PATH and Applications):\n", len(rep.Installed)); err != nil {
		return err
	}
	for _, item := range rep.Installed {
		status := "installed"
		if item.Linkable && registered[item.Name] {
			status = "AIS profile registered"
		} else if item.Linkable {
			status = "existing account; ais add agy " + item.Name
		}
		if _, err := fmt.Fprintf(a.out, "  %-3s %-17s [%s] %s\n", item.Kind, item.Name, status, item.Path); err != nil {
			return err
		}
	}
	if len(rep.Discovered) > 0 {
		regPaths := core.RegisteredAccountPaths(a.s, a.home, st)
		if _, err := fmt.Fprintf(a.out, "Discovered accounts (%d):\n", len(rep.Discovered)); err != nil {
			return err
		}
		for _, acc := range rep.Discovered {
			status := "existing account; ais add " + acc.Provider + " " + acc.SuggestedName + " --from " + acc.DataDir
			if regName, ok := regPaths[acc.Provider+"\x00"+core.CanonicalDir(acc.DataDir)]; ok {
				status = "AIS profile registered as " + regName
			}
			if !acc.PermissionOK {
				status += "; chmod 700 recommended"
			}
			if _, err := fmt.Fprintf(a.out, "  %-6s %-17s [%s] %s\n", acc.Provider, acc.SuggestedName, status, acc.DataDir); err != nil {
				return err
			}
		}
	}
	return nil
}
