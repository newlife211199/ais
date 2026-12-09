package ais

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Copy a bounded snapshot: never link mutable global auth into a profile.
const maxSnapshotBytes int64 = 128 << 20

func (p adapter) seed(src, dst string) error {
	if err := p.checkSettings(src); err != nil {
		return err
	}
	budget := maxSnapshotBytes
	for _, name := range p.assets {
		from := filepath.Join(src, name)
		if _, err := os.Lstat(from); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := copyAsset(from, filepath.Join(dst, name), map[string]bool{}, &budget, 0); err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	if p.id == "claude" {
		return seedClaudePrefs(filepath.Join(src, ".claude.json"), filepath.Join(dst, ".claude.json"))
	}
	return nil
}
func copyAsset(src, dst string, ancestors map[string]bool, budget *int64, depth int) error {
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
		if err := os.Mkdir(dst, 0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(real)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			// Exclude provider credentials even when nested in configuration assets.
			name := entry.Name()
			if name == "auth.json" || name == ".credentials.json" || name == ".git" {
				continue
			}
			if err := copyAsset(filepath.Join(real, name), filepath.Join(dst, name), ancestors, budget, depth+1); err != nil {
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
	in, err := os.Open(real)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only descriptor
	mode := os.FileMode(0600)
	if info.Mode()&0100 != 0 {
		mode = 0700
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, info.Size()+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
func seedClaudePrefs(src, dst string) error {
	f, err := os.Open(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // read/lock cleanup; no buffered writes
	b, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return err
	}
	var prefs map[string]json.RawMessage
	if json.Unmarshal(b, &prefs) != nil || prefs == nil {
		return errors.New("invalid Claude global preferences; original file unchanged")
	}
	// Known account identity, key approvals and login state are native-account specific.
	for k := range prefs {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "oauth") || strings.Contains(lower, "token") || strings.Contains(lower, "apikey") || strings.Contains(lower, "account") || strings.Contains(lower, "organization") {
			delete(prefs, k)
		}
	}
	b, err = json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(dst, append(b, '\n'), 0600)
}
