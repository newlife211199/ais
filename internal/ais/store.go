package ais

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

type profile struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	ID       string `json:"id"`
}
type state struct {
	Revision uint64            `json:"revision"`
	Version  int               `json:"version"`
	Profiles []profile         `json:"profiles"`
	Active   map[string]string `json:"active"`
}
type store struct{ root string }

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func validName(s string) bool { return namePattern.MatchString(s) && s != "default" }
func validID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && len(s) == 32
}
func knownProvider(s string) bool { return s == "codex" || s == "claude" || s == "agy" }
func newState() state             { return state{Version: 1, Profiles: []profile{}, Active: map[string]string{}} }
func (st *state) find(provider, name string) (profile, bool) {
	for _, p := range st.Profiles {
		if p.Provider == provider && p.Name == name {
			return p, true
		}
	}
	return profile{}, false
}
func (st *state) validate() error {
	if st.Version != 1 {
		return errors.New("unsupported or missing state version")
	}
	seen := map[string]bool{}
	ids := map[string]bool{}
	for _, p := range st.Profiles {
		key := p.Provider + "/" + p.Name
		if !knownProvider(p.Provider) || !validName(p.Name) || !validID(p.ID) || seen[key] || ids[p.ID] {
			return errors.New("invalid or duplicate profile in state")
		}
		seen[key] = true
		ids[p.ID] = true
	}
	for provider, name := range st.Active {
		if !knownProvider(provider) {
			return errors.New("unknown active provider")
		}
		if _, ok := st.find(provider, name); !ok {
			return errors.New("active profile missing from state")
		}
	}
	if st.Active == nil {
		st.Active = map[string]string{}
	}
	return nil
}
func privatePath(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) {
		return fmt.Errorf("unsafe file type: %s", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private permissions required on %s (chmod 700 for directories, 600 for files)", path)
	}
	return nil
}
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return privatePath(path, true)
}
func openStore(root string) (*store, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("AIS_HOME must be an absolute path")
	}
	root = filepath.Clean(root)
	if err := privateDir(root); err != nil {
		return nil, err
	}
	return &store{root: root}, nil
}
func (s *store) read() (state, error) {
	st := state{}
	path := filepath.Join(s.root, "state.json")
	if err := privatePath(path, false); err != nil {
		if os.IsNotExist(err) {
			return newState(), nil
		}
		return st, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return st, err
	}
	if info.Size() > 1<<20 {
		return st, errors.New("state.json exceeds 1 MiB limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return st, err
	}
	defer func() { _ = f.Close() }() // read/lock cleanup; no buffered writes
	dec := json.NewDecoder(io.LimitReader(f, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&st); err != nil {
		return st, errors.New("invalid state.json; restore a known-good backup (state was not reset)")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return st, errors.New("trailing or oversized state.json")
	}
	return st, st.validate()
}
func (s *store) update(ctx context.Context, fn func(*state) error) error {
	ctx, cancel := lockContext(ctx)
	defer cancel()
	release, err := takeLock(ctx, filepath.Join(s.root, "state.lock"))
	if err != nil {
		return err
	}
	defer release()
	st, err := s.read()
	if err != nil {
		return err
	}
	if err = fn(&st); err != nil {
		return err
	}
	if err = st.validate(); err != nil {
		return err
	}
	st.Revision++
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.root, "state.json"), append(b, '\n'))
}
func atomicWrite(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".ais-write-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }() // best-effort cleanup of unpublished temp file
	if _, err = f.Write(b); err != nil {
		_ = f.Close() // preserve the primary error; no pending successful write
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close() // preserve the primary error; no pending successful write
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = replaceFile(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}
func (s *store) profileRoot(p profile) (string, error) {
	if !validID(p.ID) {
		return "", errors.New("invalid profile ID")
	}
	base := filepath.Join(s.root, "profiles")
	if err := privatePath(base, true); err != nil {
		return "", err
	}
	path := filepath.Join(base, p.ID)
	if err := privatePath(path, true); err != nil {
		return "", err
	}
	return path, nil
}

// inheritedRoot recognizes only AIS-owned roots of the same provider, including
// retained generations. It never accepts an arbitrary external credential path.
func (s *store) inheritedRoot(provider, candidate string) (string, error) {
	if candidate == "" {
		return "", nil
	}
	candidate = filepath.Clean(candidate)
	id := filepath.Base(candidate)
	if filepath.Dir(candidate) != filepath.Join(s.root, "profiles") || !validID(id) {
		return "", nil
	}
	root, err := s.profileRoot(profile{ID: id})
	if err != nil {
		return "", err
	}
	metadata := filepath.Join(root, ".ais-profile.json")
	if err := privatePath(metadata, false); err != nil {
		return "", err
	}
	f, err := os.Open(metadata)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only descriptor
	var p profile
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&p) != nil || p.ID != id || p.Provider != provider || !validName(p.Name) {
		return "", errors.New("invalid inherited AIS profile metadata")
	}
	return root, nil
}
