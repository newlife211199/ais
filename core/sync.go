package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SyncOptions configures selective non-credential asset synchronization across profiles.
type SyncOptions struct {
	Provider string
	From     string
	Targets  []string
	All      bool
	Only     []string
	Force    bool
	DryRun   bool
}

// SyncTargetReport records synced, overwritten, and skipped files for one destination profile.
type SyncTargetReport struct {
	Target      string   `json:"target"`
	Copied      []string `json:"copied,omitempty"`
	Overwritten []string `json:"overwritten,omitempty"`
	Skipped     []string `json:"skipped,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// SyncReport summarizes an asset sync run across one or more target profiles.
type SyncReport struct {
	Provider string             `json:"provider"`
	From     string             `json:"from"`
	DryRun   bool               `json:"dryRun"`
	Force    bool               `json:"force"`
	Results  []SyncTargetReport `json:"results"`
}

func isSyncExcludedName(name string) bool {
	switch name {
	case "auth.json", ".credentials.json", "antigravity-oauth-token", ".git", ".ais-profile.json", AgyLinkFile, CodexLinkFile, ClaudeLinkFile, "opencode.db", "opencode.db-wal", "opencode.db-shm":
		return true
	default:
		return false
	}
}

func resolveSyncAssetsDir(p Adapter, root string) string {
	if p.ID == "opencode" {
		xdgCfg := filepath.Join(root, "xdg", "config", "opencode")
		if info, err := os.Stat(xdgCfg); err == nil && info.IsDir() {
			return xdgCfg
		}
	}
	return root
}

func (svc *Service) resolveSyncSource(st State, p Adapter, from string) (root, assetsDir, claudePrefs string, err error) {
	if from == "" || from == "default" {
		root = DefaultSourceRoot(svc.Store, svc.Env, svc.Home, p)
		assetsDir = resolveSyncAssetsDir(p, root)
		if p.ID == "claude" {
			if EnvValue(svc.Env, p.EnvKey) != "" {
				claudePrefs = filepath.Join(root, ".claude.json")
			} else {
				claudePrefs = filepath.Join(svc.Home, ".claude.json")
			}
		}
		return root, assetsDir, claudePrefs, nil
	}
	if !ValidName(from) {
		return "", "", "", errors.New("invalid source profile name")
	}
	prof, ok := st.Find(p.ID, from)
	if !ok {
		return "", "", "", fmt.Errorf("source profile %s / %s not found", p.ID, from)
	}
	root, err = svc.Store.ProfileRoot(prof)
	if err != nil {
		return "", "", "", err
	}
	switch p.ID {
	case "agy":
		root, _, err = AgyDataRoot(root, svc.Home)
		if err != nil {
			return "", "", "", err
		}
	case "codex":
		root, _, err = CodexDataRoot(root, svc.Store.Root)
		if err != nil {
			return "", "", "", err
		}
	}
	assetsDir = resolveSyncAssetsDir(p, root)
	if p.ID == "claude" {
		claudePrefs = filepath.Join(root, ".claude.json")
	}
	return root, assetsDir, claudePrefs, nil
}

func selectSyncAssetList(p Adapter, only []string) ([]string, bool, error) {
	allowed := make(map[string]bool, len(p.Assets)+1)
	for _, a := range p.Assets {
		allowed[a] = true
	}
	if p.ID == "claude" {
		allowed[".claude.json"] = true
	}
	if len(only) == 0 {
		return p.Assets, p.ID == "claude", nil
	}
	var assets []string
	includeClaudePrefs := false
	seen := map[string]bool{}
	for _, raw := range only {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if !allowed[item] {
			return nil, false, fmt.Errorf("unsupported sync asset %q for %s", item, p.ID)
		}
		if seen[item] {
			continue
		}
		seen[item] = true
		if item == ".claude.json" {
			includeClaudePrefs = true
		} else {
			assets = append(assets, item)
		}
	}
	if len(assets) == 0 && !includeClaudePrefs {
		return nil, false, errors.New("no valid assets selected in --only")
	}
	return assets, includeClaudePrefs, nil
}

func isLinkedManagedRoot(provider, root string) bool {
	switch provider {
	case "agy":
		_, err := os.Lstat(filepath.Join(root, AgyLinkFile))
		return err == nil
	case "codex":
		_, err := os.Lstat(filepath.Join(root, CodexLinkFile))
		return err == nil
	case "claude":
		_, err := os.Lstat(filepath.Join(root, ClaudeLinkFile))
		return err == nil
	default:
		return false
	}
}

func syncPathTree(src, dst, rel string, ancestors map[string]bool, budget *int64, depth int, opts SyncOptions, res *SyncTargetReport) error {
	if depth > 64 {
		return errors.New("configuration tree too deep")
	}
	real, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	if ancestors[real] {
		return errors.New("configuration symlink cycle")
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	if info.IsDir() {
		ancestors[real] = true
		defer delete(ancestors, real)
		if !opts.DryRun {
			if _, statErr := os.Lstat(dst); os.IsNotExist(statErr) {
				if err := os.MkdirAll(dst, 0700); err != nil {
					return err
				}
			} else if statErr == nil {
				if err := PrivatePath(dst, true); err != nil {
					return err
				}
			} else {
				return statErr
			}
		}
		entries, err := os.ReadDir(real)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if isSyncExcludedName(name) {
				continue
			}
			childRel := filepath.ToSlash(filepath.Join(rel, name))
			if err := syncPathTree(filepath.Join(real, name), filepath.Join(dst, name), childRel, ancestors, budget, depth+1, opts, res); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return errors.New("unsupported special file in configuration")
	}
	if info.Size() > *budget {
		return errors.New("configuration exceeds 128 MiB snapshot budget")
	}
	*budget -= info.Size()

	_, dstErr := os.Lstat(dst)
	exists := dstErr == nil
	if dstErr != nil && !os.IsNotExist(dstErr) {
		return dstErr
	}
	if exists {
		if !opts.Force {
			res.Skipped = append(res.Skipped, rel)
			return nil
		}
		if err := PrivatePath(dst, false); err != nil {
			return err
		}
	}
	if !opts.DryRun {
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		data, err := readBoundedRegularFile(real, info.Size())
		if err != nil {
			return err
		}
		if err := AtomicWrite(dst, data); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if info.Mode()&0100 != 0 {
			mode = 0700
		}
		if err := os.Chmod(dst, mode); err != nil {
			return err
		}
	}
	if exists {
		res.Overwritten = append(res.Overwritten, rel)
	} else {
		res.Copied = append(res.Copied, rel)
	}
	return nil
}

func readBoundedRegularFile(path string, expectedSize int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, expectedSize+1))
}

func syncSanitizedClaudePrefs(src, dst string, force, dryRun bool, res *SyncTargetReport) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	_, dstErr := os.Lstat(dst)
	exists := dstErr == nil
	if dstErr != nil && !os.IsNotExist(dstErr) {
		return dstErr
	}
	if exists && !force {
		res.Skipped = append(res.Skipped, ".claude.json")
		return nil
	}
	if !dryRun {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		b, readErr := io.ReadAll(io.LimitReader(f, 8<<20))
		_ = f.Close()
		if readErr != nil {
			return readErr
		}
		var prefs map[string]json.RawMessage
		if json.Unmarshal(b, &prefs) != nil || prefs == nil {
			return errors.New("invalid Claude global preferences; target unchanged")
		}
		for k := range prefs {
			lower := strings.ToLower(k)
			if strings.Contains(lower, "oauth") || strings.Contains(lower, "token") || strings.Contains(lower, "apikey") || strings.Contains(lower, "account") || strings.Contains(lower, "organization") {
				delete(prefs, k)
			}
		}
		out, err := json.MarshalIndent(prefs, "", "  ")
		if err != nil {
			return err
		}
		if err := AtomicWrite(dst, append(out, '\n')); err != nil {
			return err
		}
	}
	if exists {
		res.Overwritten = append(res.Overwritten, ".claude.json")
	} else {
		res.Copied = append(res.Copied, ".claude.json")
	}
	return nil
}

// SyncProfileAssets selectively copies non-credential configuration assets from a source
// ("default" or registered profile) to one or more AIS-managed target profiles.
func (svc *Service) SyncProfileAssets(ctx context.Context, opts SyncOptions) (SyncReport, error) {
	if err := ctx.Err(); err != nil {
		return SyncReport{}, err
	}
	p, err := AdapterFor(opts.Provider)
	if err != nil {
		return SyncReport{}, err
	}
	from := opts.From
	if from == "" {
		from = "default"
	}
	assets, includeClaudePrefs, err := selectSyncAssetList(p, opts.Only)
	if err != nil {
		return SyncReport{}, err
	}

	st, err := svc.Store.Read()
	if err != nil {
		return SyncReport{}, err
	}
	srcRoot, srcAssetsDir, srcClaudePrefs, err := svc.resolveSyncSource(st, p, from)
	if err != nil {
		return SyncReport{}, err
	}
	if err := p.CheckSettings(srcRoot); err != nil {
		return SyncReport{}, err
	}

	var targetProfiles []Profile
	if opts.All {
		for _, prof := range st.Profiles {
			if prof.Provider == p.ID && prof.Name != from {
				targetProfiles = append(targetProfiles, prof)
			}
		}
		SortProfiles(targetProfiles)
	} else {
		if len(opts.Targets) == 0 {
			return SyncReport{}, errors.New("specify target profile name(s) or --all")
		}
		for _, name := range opts.Targets {
			if !ValidName(name) {
				return SyncReport{}, fmt.Errorf("invalid target profile name: %s", name)
			}
			if name == from {
				return SyncReport{}, fmt.Errorf("target %s cannot equal source", name)
			}
			prof, ok := st.Find(p.ID, name)
			if !ok {
				return SyncReport{}, fmt.Errorf("target profile %s / %s not found", p.ID, name)
			}
			targetProfiles = append(targetProfiles, prof)
		}
	}
	if len(targetProfiles) == 0 {
		return SyncReport{}, errors.New("no target profiles found to sync")
	}

	rep := SyncReport{
		Provider: p.ID,
		From:     from,
		DryRun:   opts.DryRun,
		Force:    opts.Force,
		Results:  make([]SyncTargetReport, 0, len(targetProfiles)),
	}

	for _, prof := range targetProfiles {
		res := SyncTargetReport{Target: prof.Name}
		dstRoot, rootErr := svc.Store.ProfileRoot(prof)
		if rootErr != nil {
			res.Error = rootErr.Error()
			rep.Results = append(rep.Results, res)
			continue
		}
		if isLinkedManagedRoot(p.ID, dstRoot) {
			res.Error = "skipped linked external account (only AIS-managed profiles are modified)"
			rep.Results = append(rep.Results, res)
			continue
		}
		dstAssetsDir := resolveSyncAssetsDir(p, dstRoot)
		if p.ID == "opencode" && !opts.DryRun {
			if err := os.MkdirAll(dstAssetsDir, 0700); err != nil {
				res.Error = err.Error()
				rep.Results = append(rep.Results, res)
				continue
			}
		}
		budget := maxSnapshotBytes
		for _, asset := range assets {
			srcPath := filepath.Join(srcAssetsDir, asset)
			if _, statErr := os.Lstat(srcPath); os.IsNotExist(statErr) {
				continue
			} else if statErr != nil {
				res.Error = statErr.Error()
				break
			}
			if err := syncPathTree(srcPath, filepath.Join(dstAssetsDir, asset), asset, map[string]bool{}, &budget, 0, opts, &res); err != nil {
				res.Error = err.Error()
				break
			}
		}
		if res.Error == "" && includeClaudePrefs && srcClaudePrefs != "" {
			if err := syncSanitizedClaudePrefs(srcClaudePrefs, filepath.Join(dstRoot, ".claude.json"), opts.Force, opts.DryRun, &res); err != nil {
				res.Error = err.Error()
			}
		}
		rep.Results = append(rep.Results, res)
	}
	return rep, nil
}
