package core

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	ProjectConfigFile     = ".aisrc"
	maxProjectConfigBytes = 8 << 10
	maxProjectWalkDepth   = 32
)

// ProjectConfig holds per-directory profile pins parsed from .aisrc.
type ProjectConfig struct {
	Path     string
	Profiles map[string]string
}

// ParseProjectConfig validates and parses a single non-symlink .aisrc file.
func ParseProjectConfig(path string) (ProjectConfig, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return ProjectConfig{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ProjectConfig{}, fmt.Errorf("unsafe .aisrc file: %s", path)
	}
	if info.Size() > maxProjectConfigBytes {
		return ProjectConfig{}, fmt.Errorf(".aisrc exceeds %d byte limit", maxProjectConfigBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return ProjectConfig{}, err
	}
	defer func() { _ = f.Close() }()

	profiles := map[string]string{}
	scanner := bufio.NewScanner(io.LimitReader(f, maxProjectConfigBytes+1))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return ProjectConfig{}, fmt.Errorf("invalid .aisrc line %d: expected provider=profile", lineNo)
		}
		provider := strings.TrimSpace(k)
		profile := strings.TrimSpace(v)
		if !KnownProvider(provider) {
			return ProjectConfig{}, fmt.Errorf("unknown provider %q in .aisrc line %d", provider, lineNo)
		}
		if profile != "default" && !ValidName(profile) {
			return ProjectConfig{}, fmt.Errorf("invalid profile %q for %s in .aisrc line %d", profile, provider, lineNo)
		}
		if _, dup := profiles[provider]; dup {
			return ProjectConfig{}, fmt.Errorf("duplicate provider %q in .aisrc line %d", provider, lineNo)
		}
		profiles[provider] = profile
	}
	if err := scanner.Err(); err != nil {
		return ProjectConfig{}, err
	}
	return ProjectConfig{Path: path, Profiles: profiles}, nil
}

// FindProjectConfig walks upward from cwd (stopping at home when inside home,
// or after 32 parent directories) looking for the nearest .aisrc file.
func FindProjectConfig(cwd, home string) (ProjectConfig, bool, error) {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return ProjectConfig{}, false, nil
	}
	dir := CanonicalDir(cwd)
	cleanHome := ""
	if home != "" && filepath.IsAbs(home) {
		cleanHome = CanonicalDir(home)
	}
	insideHome := cleanHome != "" && (dir == cleanHome || strings.HasPrefix(dir, cleanHome+string(filepath.Separator)))

	for range maxProjectWalkDepth {
		candidate := filepath.Join(dir, ProjectConfigFile)
		if _, err := os.Lstat(candidate); err == nil {
			cfg, parseErr := ParseProjectConfig(candidate)
			if parseErr != nil {
				return ProjectConfig{}, true, parseErr
			}
			return cfg, true, nil
		} else if !os.IsNotExist(err) {
			return ProjectConfig{}, false, err
		}
		if insideHome && dir == cleanHome {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ProjectConfig{}, false, nil
}

func formatProjectConfig(profiles map[string]string) []byte {
	keys := make([]string, 0, len(profiles))
	for k := range profiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(profiles[k])
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// WriteProjectPin sets provider=profile inside dir/.aisrc.
func WriteProjectPin(dir, provider, profile string) error {
	if !KnownProvider(provider) {
		return errors.New("unknown provider")
	}
	if profile != "default" && !ValidName(profile) {
		return errors.New("invalid profile name")
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("absolute directory required for .aisrc")
	}
	path := filepath.Join(dir, ProjectConfigFile)
	profiles := map[string]string{}
	if _, err := os.Lstat(path); err == nil {
		cfg, parseErr := ParseProjectConfig(path)
		if parseErr != nil {
			return parseErr
		}
		profiles = cfg.Profiles
	} else if !os.IsNotExist(err) {
		return err
	}
	profiles[provider] = profile
	return AtomicWrite(path, formatProjectConfig(profiles))
}

// RemoveProjectPin deletes provider from dir/.aisrc (and removes .aisrc if empty).
func RemoveProjectPin(dir, provider string) error {
	if !KnownProvider(provider) {
		return errors.New("unknown provider")
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("absolute directory required for .aisrc")
	}
	path := filepath.Join(dir, ProjectConfigFile)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	cfg, err := ParseProjectConfig(path)
	if err != nil {
		return err
	}
	delete(cfg.Profiles, provider)
	if len(cfg.Profiles) == 0 {
		return os.Remove(path)
	}
	return AtomicWrite(path, formatProjectConfig(cfg.Profiles))
}
