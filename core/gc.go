package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RetainedRoot describes a profile directory under AIS_HOME/profiles that is not
// currently registered in state.json.
type RetainedRoot struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Provider    string `json:"provider,omitempty"`
	Name        string `json:"name,omitempty"`
	Linked      bool   `json:"linked"`
	SizeBytes   int64  `json:"sizeBytes"`
	UnsafeError string `json:"unsafeError,omitempty"`
}

// GCOptions controls retained-root inspection and pruning.
type GCOptions struct {
	DryRun bool
	Logout bool
	IDs    []string
}

// GCReport summarizes retained profile roots found and any deletions performed.
type GCReport struct {
	DryRun       bool           `json:"dryRun"`
	Logout       bool           `json:"logout"`
	TotalCount   int            `json:"totalCount"`
	TotalBytes   int64          `json:"totalBytes"`
	DeletedCount int            `json:"deletedCount"`
	FreedBytes   int64          `json:"freedBytes"`
	Roots        []RetainedRoot `json:"roots"`
	Errors       []string       `json:"errors,omitempty"`
}

func scanRetainedRoots(s *Store, st State) ([]RetainedRoot, error) {
	base := filepath.Join(s.Root, "profiles")
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return []RetainedRoot{}, nil
		}
		return nil, err
	}
	if err := PrivatePath(base, true); err != nil {
		return nil, err
	}
	activeIDs := make(map[string]bool, len(st.Profiles))
	for _, p := range st.Profiles {
		activeIDs[p.ID] = true
	}
	roots := make([]RetainedRoot, 0)
	for _, entry := range entries {
		id := entry.Name()
		if !ValidID(id) || activeIDs[id] {
			continue
		}
		root := filepath.Join(base, id)
		roots = append(roots, inspectRetainedRoot(id, root))
	}
	sort.Slice(roots, func(i, j int) bool {
		return roots[i].ID < roots[j].ID
	})
	return roots, nil
}

func inspectRetainedRoot(id, root string) RetainedRoot {
	item := RetainedRoot{ID: id, Path: root}
	info, err := os.Lstat(root)
	if err != nil {
		item.UnsafeError = err.Error()
		return item
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		item.UnsafeError = "unsafe profile directory type or symlink"
		return item
	}
	if privErr := PrivatePath(root, true); privErr != nil {
		item.UnsafeError = privErr.Error()
	}
	if prof, ok := readRetainedProfileMeta(filepath.Join(root, ".ais-profile.json")); ok {
		item.Provider = prof.Provider
		item.Name = prof.Name
	}
	for _, linkFile := range []string{AgyLinkFile, CodexLinkFile, ClaudeLinkFile} {
		if _, linkErr := os.Lstat(filepath.Join(root, linkFile)); linkErr == nil {
			item.Linked = true
			break
		}
	}
	item.SizeBytes = dirSizeBytes(root)
	return item
}

func readRetainedProfileMeta(path string) (Profile, bool) {
	if PrivatePath(path, false) != nil {
		return Profile{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return Profile{}, false
	}
	defer func() { _ = f.Close() }()
	var p Profile
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&p) != nil {
		return Profile{}, false
	}
	if !KnownProvider(p.Provider) || !ValidName(p.Name) {
		return Profile{}, false
	}
	return p, true
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if info, statErr := d.Info(); statErr == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// ListRetainedRoots returns retained profile directories not active in state.json.
func (svc *Service) ListRetainedRoots() (GCReport, error) {
	st, err := svc.Store.Read()
	if err != nil {
		return GCReport{}, err
	}
	roots, err := scanRetainedRoots(svc.Store, st)
	if err != nil {
		return GCReport{}, err
	}
	rep := GCReport{
		DryRun:     true,
		TotalCount: len(roots),
		Roots:      roots,
	}
	for _, r := range roots {
		rep.TotalBytes += r.SizeBytes
	}
	return rep, nil
}

// PruneRetainedRoots inspects or deletes retained profile directories under state.lock.
func (svc *Service) PruneRetainedRoots(ctx context.Context, opts GCOptions) (GCReport, error) {
	if opts.DryRun {
		rep, err := svc.ListRetainedRoots()
		if err != nil {
			return GCReport{}, err
		}
		rep.Logout = opts.Logout
		return rep, nil
	}

	lockCtx, cancel := LockContext(ctx)
	defer cancel()
	release, err := TakeLock(lockCtx, filepath.Join(svc.Store.Root, "state.lock"))
	if err != nil {
		return GCReport{}, err
	}
	defer release()

	st, err := svc.Store.Read()
	if err != nil {
		return GCReport{}, err
	}
	roots, err := scanRetainedRoots(svc.Store, st)
	if err != nil {
		return GCReport{}, err
	}
	selected := make(map[string]bool, len(opts.IDs))
	for _, id := range opts.IDs {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			selected[trimmed] = true
		}
	}

	rep := GCReport{
		DryRun: false,
		Logout: opts.Logout,
		Roots:  make([]RetainedRoot, 0, len(roots)),
	}
	for _, root := range roots {
		if len(selected) > 0 && !selected[root.ID] {
			continue
		}
		rep.Roots = append(rep.Roots, root)
		rep.TotalCount++
		rep.TotalBytes += root.SizeBytes

		info, lerr := os.Lstat(root.Path)
		if lerr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: skipped unsafe entry", root.ID))
			continue
		}
		if opts.Logout && !root.Linked && KnownProvider(root.Provider) {
			if privErr := PrivatePath(root.Path, true); privErr != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", root.ID, privErr))
				continue
			}
			if logoutErr := svc.logoutRetainedRoot(ctx, root); logoutErr != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", root.ID, logoutErr))
				continue
			}
		}
		if rmErr := os.RemoveAll(root.Path); rmErr != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", root.ID, rmErr))
			continue
		}
		rep.DeletedCount++
		rep.FreedBytes += root.SizeBytes
	}
	return rep, nil
}

func (svc *Service) logoutRetainedRoot(ctx context.Context, root RetainedRoot) error {
	p, err := AdapterFor(root.Provider)
	if err != nil {
		return err
	}
	if err := p.Supported(); err != nil {
		return err
	}
	self := svc.Self
	if self == "" {
		self, err = os.Executable()
		if err != nil {
			return err
		}
	}
	native, err := FindNative(p.ID, EnvValue(svc.Env, "PATH"), self)
	if err != nil {
		return err
	}
	procEnv, err := p.Environment(svc.Env, root.Path)
	if err != nil {
		return err
	}
	return p.Logout(ctx, native, procEnv)
}
