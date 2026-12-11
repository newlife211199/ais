package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type DoctorLine struct {
	Level   string `json:"level"` // "OK", "WARN", "FAIL", "INFO"
	Message string `json:"message"`
}

type DoctorReport struct {
	Version       string              `json:"version"`
	Platform      string              `json:"platform"`
	StateRoot     string              `json:"stateRoot"`
	Lines         []DoctorLine        `json:"lines"`
	Installed     []DiscoveredAI      `json:"installed"`
	Discovered    []DiscoveredAccount `json:"discovered"`
	RegisteredCnt int                 `json:"registeredCount"`
	RetainedCnt   int                 `json:"retainedCount"`
	Problems      int                 `json:"problems"`
}

func BuildDoctorReport(ctx context.Context, s *Store, home string, env []string, self string, auth bool) (DoctorReport, error) {
	st, err := s.Read()
	if err != nil {
		return DoctorReport{}, err
	}
	rep := DoctorReport{
		Version:       Version,
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		StateRoot:     s.Root,
		RegisteredCnt: len(st.Profiles),
	}
	add := func(level, msg string) {
		rep.Lines = append(rep.Lines, DoctorLine{Level: level, Message: msg})
	}
	add("OK", "private state: "+s.Root)

	doctorProviders := []string{"codex", "claude", "agy"}
	for _, prof := range st.Profiles {
		if prof.Provider == "opencode" {
			doctorProviders = append(doctorProviders, "opencode")
			break
		}
	}
	for _, id := range doctorProviders {
		p, _ := AdapterFor(id)
		native, e := FindNative(id, EnvValue(env, "PATH"), self)
		if e != nil {
			for _, profile := range st.Profiles {
				if profile.Provider == id {
					rep.Problems++
					break
				}
			}
			add("WARN", fmt.Sprintf("%s: native CLI not found", id))
			continue
		}
		add("OK", fmt.Sprintf("%s executable: %s", id, native))
		if e = p.Supported(); e != nil {
			for _, profile := range st.Profiles {
				if profile.Provider == id {
					rep.Problems++
					add("FAIL", fmt.Sprintf("%s / %s: registered profile has no verified isolation adapter; unregister with ais rm %s %s (credentials retained)", id, profile.Name, id, profile.Name))
				}
			}
			add("WARN", e.Error())
			continue
		}
		if e = p.CheckVersion(ctx, native); e != nil {
			add("WARN", e.Error())
			if id == "agy" {
				for _, profile := range st.Profiles {
					if profile.Provider == id {
						rep.Problems++
						add("FAIL", fmt.Sprintf("%s / %s: native version is outside verified isolation boundary", id, profile.Name))
					}
				}
				continue
			}
		}
		if _, e = p.Environment(env, "diagnostic"); e != nil {
			add("WARN", e.Error())
		}
		for _, profile := range st.Profiles {
			if profile.Provider != id {
				continue
			}
			root, e := s.ProfileRoot(profile)
			if e != nil {
				add("FAIL", fmt.Sprintf("%s / %s: invalid profile directory", id, profile.Name))
				rep.Problems++
				continue
			}
			for _, file := range []string{"auth.json", ".credentials.json", "antigravity-oauth-token", ".ais-profile.json"} {
				if e = PrivatePath(filepath.Join(root, file), false); e != nil && !os.IsNotExist(e) {
					add("FAIL", fmt.Sprintf("%s / %s: unsafe %s", id, profile.Name, file))
					rep.Problems++
				}
			}
			effectiveRoot := root
			if id == "codex" {
				resolvedRoot, linked, linkErr := CodexDataRoot(root, s.Root)
				if linkErr != nil {
					add("FAIL", fmt.Sprintf("codex / %s: invalid linked directory", profile.Name))
					rep.Problems++
					continue
				}
				if linked {
					if e = PrivatePath(filepath.Join(resolvedRoot, "auth.json"), false); e != nil {
						add("FAIL", fmt.Sprintf("codex / %s: unsafe or missing linked auth.json", profile.Name))
						rep.Problems++
					}
				}
				effectiveRoot = resolvedRoot
			}
			if id == "claude" {
				resolvedRoot, _, linkErr := ClaudeDataRoot(root, s.Root)
				if linkErr != nil {
					add("FAIL", fmt.Sprintf("claude / %s: invalid linked directory", profile.Name))
					rep.Problems++
					continue
				}
				effectiveRoot = resolvedRoot
			}
			if id == "agy" {
				procEnv, e := p.Environment(env, effectiveRoot)
				if e == nil {
					credential, pathErr := p.CredentialPath(effectiveRoot, procEnv)
					if pathErr != nil || PrivatePath(credential, false) != nil {
						add("FAIL", fmt.Sprintf("agy / %s: native credential file unavailable or unsafe", profile.Name))
						rep.Problems++
					}
				}
			}
			if auth {
				procEnv, e := p.Environment(env, effectiveRoot)
				if e != nil {
					rep.Problems++
					continue
				}
				if p.LoggedIn(ctx, native, procEnv) {
					add("OK", fmt.Sprintf("%s / %s: native OAuth status authenticated", id, profile.Name))
				} else {
					add("FAIL", fmt.Sprintf("%s / %s: native OAuth status unavailable; run ais login", id, profile.Name))
					rep.Problems++
				}
			}
		}
	}

	entries, e := os.ReadDir(filepath.Join(s.Root, "profiles"))
	if e != nil && !os.IsNotExist(e) {
		return DoctorReport{}, e
	}
	activeIDs := map[string]bool{}
	for _, p := range st.Profiles {
		activeIDs[p.ID] = true
	}
	for _, entry := range entries {
		if ValidID(entry.Name()) && !activeIDs[entry.Name()] {
			rep.RetainedCnt++
		}
	}

	add("INFO", fmt.Sprintf("%d registered profiles; %d retained roots (old/removed/interrupted login).", len(st.Profiles), rep.RetainedCnt))
	add("INFO", "PATH must contain the AIS bin directory before native CLI directories; aliases may bypass it.")
	add("INFO", "AIS does not verify live refresh or make model requests. Managed agy requires macOS and native >= 1.5.27.")
	add("INFO", "native model routing, explicit auth/config flags and managed policies retain native behavior.")

	rep.Installed = ScanInstalled(home, EnvValue(env, "PATH"), self)
	rep.Discovered = DiscoverAccounts(home, EnvValue(env, "PATH"), self)
	if runtime.GOOS == "windows" {
		add("WARN", "Windows is experimental; ACL and console behavior are not certified.")
	}
	// Precompute registration lookup helper for display callers.
	_ = strings.TrimSpace
	return rep, nil
}
