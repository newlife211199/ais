package ais

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type quotaBucket struct {
	Name              string
	Window            string
	RemainingFraction float64
	ResetTime         time.Time
}

type quotaGroup struct {
	Name    string
	Buckets []quotaBucket
}

func parseAgyUsage(body []byte) ([]quotaGroup, error) {
	var raw struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Name              string   `json:"name"`
						Window            string   `json:"window"`
						RemainingFraction *float64 `json:"remaining_fraction"`
						ResetTime         string   `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.Unmarshal(body, &raw) != nil || raw.Status != "SUCCESS" || raw.Command.Name != "usage" || len(raw.Command.Data.Groups) == 0 || len(raw.Command.Data.Groups) > 16 {
		return nil, errors.New("native Antigravity quota format unavailable")
	}
	groups := make([]quotaGroup, 0, len(raw.Command.Data.Groups))
	for _, group := range raw.Command.Data.Groups {
		if group.Name == "" || len(group.Buckets) == 0 || len(group.Buckets) > 32 {
			return nil, errors.New("native Antigravity quota format unavailable")
		}
		parsed := quotaGroup{Name: cleanQuotaLabel(group.Name)}
		for _, bucket := range group.Buckets {
			if bucket.Name == "" || bucket.Window == "" || bucket.RemainingFraction == nil || *bucket.RemainingFraction < 0 || *bucket.RemainingFraction > 1 {
				return nil, errors.New("native Antigravity quota format unavailable")
			}
			item := quotaBucket{Name: cleanQuotaLabel(bucket.Name), Window: cleanQuotaLabel(bucket.Window), RemainingFraction: *bucket.RemainingFraction}
			if bucket.ResetTime != "" {
				var err error
				item.ResetTime, err = time.Parse(time.RFC3339, bucket.ResetTime)
				if err != nil {
					return nil, errors.New("native Antigravity quota format unavailable")
				}
			}
			parsed.Buckets = append(parsed.Buckets, item)
		}
		groups = append(groups, parsed)
	}
	return groups, nil
}

func cleanQuotaLabel(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r == 127 {
			continue
		}
		if b.Len() >= 80 {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

type quotaOutput struct{ bytes.Buffer }

func (b *quotaOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 1<<20 {
		return 0, errors.New("native quota output too large")
	}
	return b.Buffer.Write(p)
}

func (a *app) agyUsage(ctx context.Context, p adapter, native string, profile profile) ([]quotaGroup, error) {
	root, err := a.s.profileRoot(profile)
	if err != nil {
		return nil, err
	}
	if err := p.checkSettings(root); err != nil {
		return nil, err
	}
	env, err := p.environment(a.env, root)
	if err != nil {
		return nil, err
	}
	credential, err := p.credentialPath(root, env)
	if err != nil || privatePath(credential, false) != nil {
		return nil, errors.New("native credential unavailable or unsafe")
	}
	if filepath.Dir(credential) != root {
		if err := p.checkSettings(filepath.Dir(credential)); err != nil {
			return nil, err
		}
	}
	args, err := p.nativeArgs(root, env, []string{"usage", "--json"})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, native, args...)
	command.Env = env
	command.Stderr = io.Discard // Native errors can contain account or credential details.
	var output quotaOutput
	command.Stdout = &output
	if err := command.Run(); err != nil {
		return nil, errors.New("native usage check failed")
	}
	return parseAgyUsage(output.Bytes())
}

func (a *app) usage(ctx context.Context) error {
	st, err := a.s.read()
	if err != nil {
		return err
	}
	sortProfiles(st.Profiles)
	if _, err := fmt.Fprintf(a.out, "AIS usage  •  started %s\n", time.Now().Format("2006-01-02 15:04 MST")); err != nil {
		return err
	}
	var agyProfiles []profile
	for _, profile := range st.Profiles {
		if profile.Provider == "agy" {
			agyProfiles = append(agyProfiles, profile)
		}
	}
	if _, err := fmt.Fprintln(a.out, "\nANTIGRAVITY"); err != nil {
		return err
	}
	if len(agyProfiles) == 0 {
		if _, err := fmt.Fprintln(a.out, "  No registered accounts"); err != nil {
			return err
		}
	}
	var native string
	var setupError error
	if len(agyProfiles) > 0 {
		p, _ := adapterFor("agy")
		setupError = p.supported()
		if setupError == nil {
			var self string
			self, setupError = os.Executable()
			if setupError == nil {
				native, setupError = findNative("agy", envValue(a.env, "PATH"), self)
			}
			if setupError == nil {
				setupError = p.checkVersion(ctx, native)
			}
		}
	}
	failed := false
	for _, profile := range agyProfiles {
		if _, err := fmt.Fprintf(a.out, "  %s\n", accountLabel(profile.Name, st.Active["agy"] == profile.Name)); err != nil {
			return err
		}
		var groups []quotaGroup
		var probeErr error
		if setupError != nil {
			probeErr = setupError
		} else {
			p, _ := adapterFor("agy")
			groups, probeErr = a.agyUsage(ctx, p, native, profile)
		}
		if probeErr != nil {
			failed = true
			if _, err := fmt.Fprintln(a.out, "    unavailable (native quota check failed)"); err != nil {
				return err
			}
			continue
		}
		for _, group := range groups {
			var line strings.Builder
			fmt.Fprintf(&line, "    %s: ", group.Name)
			for i, bucket := range group.Buckets {
				if i > 0 {
					line.WriteString(" · ")
				}
				reset := "reset ?"
				if !bucket.ResetTime.IsZero() {
					reset = "reset " + bucket.ResetTime.Local().Format("2006-01-02 15:04")
				}
				fmt.Fprintf(&line, "%s %.1f%% (%s)", bucket.Window, bucket.RemainingFraction*100, reset)
			}
			if _, err := fmt.Fprintln(a.out, line.String()); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintln(a.out, "\nCODEX\n  unavailable in AIS; check /status in Codex or Settings → Usage\n\nCLAUDE CODE\n  unavailable in AIS; check /usage after signing in"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "\nOther detected AI: usage adapters unavailable. Quotas are provider-specific and are not added together."); err != nil {
		return err
	}
	if failed {
		return errors.New("one or more native usage checks failed")
	}
	return nil
}
