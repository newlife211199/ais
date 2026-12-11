// Package core implements AIS local account management, provider isolation,
// inventory discovery, native usage probing, and diagnostics.
package core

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
	"time"
)

// Version is set by release builds.
var Version = "0.1.0-dev"

// Profile represents a registered AIS account profile.
type Profile struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	ID       string `json:"id"`
}

// State represents the persisted AIS state registry (~/.ais/state.json).
type State struct {
	Revision uint64            `json:"revision"`
	Version  int               `json:"version"`
	Profiles []Profile         `json:"profiles"`
	Active   map[string]string `json:"active"`
}

// Store manages locked, atomic reads and writes to AIS_HOME.
type Store struct {
	Root string
}

var NamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func ValidName(s string) bool { return NamePattern.MatchString(s) && s != "default" }

func ValidID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && len(s) == 32
}

func KnownProvider(s string) bool {
	return s == "codex" || s == "claude" || s == "agy" || s == "opencode"
}

func NewState() State {
	return State{Version: 1, Profiles: []Profile{}, Active: map[string]string{}}
}

func (st *State) Find(provider, name string) (Profile, bool) {
	for _, p := range st.Profiles {
		if p.Provider == provider && p.Name == name {
			return p, true
		}
	}
	return Profile{}, false
}

func (st *State) Validate() error {
	if st.Version != 1 {
		return errors.New("unsupported or missing state version")
	}
	seen := map[string]bool{}
	ids := map[string]bool{}
	for _, p := range st.Profiles {
		key := p.Provider + "/" + p.Name
		if !KnownProvider(p.Provider) || !ValidName(p.Name) || !ValidID(p.ID) || seen[key] || ids[p.ID] {
			return errors.New("invalid or duplicate profile in state")
		}
		seen[key] = true
		ids[p.ID] = true
	}
	for provider, name := range st.Active {
		if !KnownProvider(provider) {
			return errors.New("unknown active provider")
		}
		if _, ok := st.Find(provider, name); !ok {
			return errors.New("active profile missing from state")
		}
	}
	if st.Active == nil {
		st.Active = map[string]string{}
	}
	return nil
}

func PrivatePath(path string, dir bool) error {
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

func PrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return PrivatePath(path, true)
}

func OpenStore(root string) (*Store, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("AIS_HOME must be an absolute path")
	}
	root = filepath.Clean(root)
	if err := PrivateDir(root); err != nil {
		return nil, err
	}
	return &Store{Root: root}, nil
}

func (s *Store) Read() (State, error) {
	st := State{}
	path := filepath.Join(s.Root, "state.json")
	if err := PrivatePath(path, false); err != nil {
		if os.IsNotExist(err) {
			return NewState(), nil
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
	return st, st.Validate()
}

func (s *Store) Update(ctx context.Context, fn func(*State) error) error {
	ctx, cancel := LockContext(ctx)
	defer cancel()
	release, err := TakeLock(ctx, filepath.Join(s.Root, "state.lock"))
	if err != nil {
		return err
	}
	defer release()
	st, err := s.Read()
	if err != nil {
		return err
	}
	if err = fn(&st); err != nil {
		return err
	}
	if err = st.Validate(); err != nil {
		return err
	}
	st.Revision++
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(s.Root, "state.json"), append(b, '\n'))
}

func AtomicWrite(path string, b []byte) error {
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
	if err = ReplaceFile(tmp, path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

func (s *Store) ProfileRoot(p Profile) (string, error) {
	if !ValidID(p.ID) {
		return "", errors.New("invalid profile ID")
	}
	base := filepath.Join(s.Root, "profiles")
	if err := PrivatePath(base, true); err != nil {
		return "", err
	}
	path := filepath.Join(base, p.ID)
	if err := PrivatePath(path, true); err != nil {
		return "", err
	}
	return path, nil
}

// InheritedRoot recognizes only AIS-owned roots of the same provider, including
// retained generations. It never accepts an arbitrary external credential path.
func (s *Store) InheritedRoot(provider, candidate string) (string, error) {
	if candidate == "" {
		return "", nil
	}
	candidate = filepath.Clean(candidate)
	id := filepath.Base(candidate)
	if filepath.Dir(candidate) != filepath.Join(s.Root, "profiles") || !ValidID(id) {
		return "", nil
	}
	root, err := s.ProfileRoot(Profile{ID: id})
	if err != nil {
		return "", err
	}
	metadata := filepath.Join(root, ".ais-profile.json")
	if err := PrivatePath(metadata, false); err != nil {
		return "", err
	}
	f, err := os.Open(metadata)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only descriptor
	var p Profile
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&p) != nil || p.ID != id || p.Provider != provider || !ValidName(p.Name) {
		return "", errors.New("invalid inherited AIS profile metadata")
	}
	return root, nil
}

func LockContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 5*time.Second)
}
