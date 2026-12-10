package ais

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func (a *app) doctor(ctx context.Context, auth bool) error {
	st, err := a.s.read()
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "AIS", Version, "—", runtime.GOOS+"/"+runtime.GOARCH); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "OK private state:", a.s.root); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	problems := 0
	for _, id := range []string{"codex", "claude", "agy"} {
		p, _ := adapterFor(id)
		native, e := findNative(id, envValue(a.env, "PATH"), self)
		if e != nil {
			for _, profile := range st.Profiles {
				if profile.Provider == id {
					problems++
					break
				}
			}
			if _, err := fmt.Fprintf(a.out, "WARN %s: native CLI not found\n", id); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(a.out, "OK %s executable: %s\n", id, native); err != nil {
			return err
		}
		if e = p.supported(); e != nil {
			for _, profile := range st.Profiles {
				if profile.Provider == id {
					problems++
					if _, err := fmt.Fprintf(a.out, "FAIL %s / %s: registered profile has no verified isolation adapter; unregister with ais rm %s %s (credentials retained)\n", id, profile.Name, id, profile.Name); err != nil {
						return err
					}
				}
			}
			if _, err := fmt.Fprintln(a.out, "WARN", e); err != nil {
				return err
			}
			continue
		}
		if e = p.checkVersion(ctx, native); e != nil {
			if _, err := fmt.Fprintln(a.out, "WARN", e); err != nil {
				return err
			}
			if id == "agy" {
				for _, profile := range st.Profiles {
					if profile.Provider == id {
						problems++
						if _, err := fmt.Fprintf(a.out, "FAIL %s / %s: native version is outside verified isolation boundary\n", id, profile.Name); err != nil {
							return err
						}
					}
				}
				continue
			}
		}
		if _, e = p.environment(a.env, "diagnostic"); e != nil {
			if _, err := fmt.Fprintln(a.out, "WARN", e); err != nil {
				return err
			}
		}
		for _, profile := range st.Profiles {
			if profile.Provider != id {
				continue
			}
			root, e := a.s.profileRoot(profile)
			if e != nil {
				if _, err := fmt.Fprintf(a.out, "FAIL %s / %s: invalid profile directory\n", id, profile.Name); err != nil {
					return err
				}
				problems++
				continue
			}
			for _, file := range []string{"auth.json", ".credentials.json", "antigravity-oauth-token", ".ais-profile.json"} {
				if e = privatePath(filepath.Join(root, file), false); e != nil && !os.IsNotExist(e) {
					if _, err := fmt.Fprintf(a.out, "FAIL %s / %s: unsafe %s\n", id, profile.Name, file); err != nil {
						return err
					}
					problems++
				}
			}
			effectiveRoot := root
			if id == "codex" {
				resolvedRoot, linked, linkErr := codexDataRoot(root, a.s.root)
				if linkErr != nil {
					if _, err := fmt.Fprintf(a.out, "FAIL codex / %s: invalid linked directory\n", profile.Name); err != nil {
						return err
					}
					problems++
					continue
				}
				if linked {
					if e = privatePath(filepath.Join(resolvedRoot, "auth.json"), false); e != nil {
						if _, err := fmt.Fprintf(a.out, "FAIL codex / %s: unsafe or missing linked auth.json\n", profile.Name); err != nil {
							return err
						}
						problems++
					}
				}
				effectiveRoot = resolvedRoot
			}
			if id == "agy" {
				env, e := p.environment(a.env, effectiveRoot)
				if e == nil {
					credential, pathErr := p.credentialPath(effectiveRoot, env)
					if pathErr != nil || privatePath(credential, false) != nil {
						if _, err := fmt.Fprintf(a.out, "FAIL agy / %s: native credential file unavailable or unsafe\n", profile.Name); err != nil {
							return err
						}
						problems++
					}
				}
			}
			if auth {
				env, e := p.environment(a.env, effectiveRoot)
				if e != nil {
					problems++
					continue
				}
				if p.loggedIn(ctx, native, env) {
					if _, err := fmt.Fprintf(a.out, "OK %s / %s: native OAuth status authenticated\n", id, profile.Name); err != nil {
						return err
					}
				} else {
					if _, err := fmt.Fprintf(a.out, "FAIL %s / %s: native OAuth status unavailable; run ais login\n", id, profile.Name); err != nil {
						return err
					}
					problems++
				}
			}
		}
	}
	entries, e := os.ReadDir(filepath.Join(a.s.root, "profiles"))
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	activeIDs := map[string]bool{}
	for _, p := range st.Profiles {
		activeIDs[p.ID] = true
	}
	retained := 0
	for _, entry := range entries {
		if validID(entry.Name()) && !activeIDs[entry.Name()] {
			retained++
		}
	}
	if _, err := fmt.Fprintf(a.out, "INFO %d registered profiles; %d retained roots (old/removed/interrupted login).\n", len(st.Profiles), retained); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "INFO PATH must contain the AIS bin directory before native CLI directories; aliases may bypass it."); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "INFO AIS does not verify live refresh or make model requests. Managed agy requires macOS and native 1.5.27."); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.out, "INFO native model routing, explicit auth/config flags and managed policies retain native behavior."); err != nil {
		return err
	}
	if err := a.printInstalled(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		if _, err := fmt.Fprintln(a.out, "WARN Windows is experimental; ACL and console behavior are not certified."); err != nil {
			return err
		}
	}
	if problems > 0 {
		return errors.New("doctor found issues; see diagnostics above")
	}
	return nil
}
