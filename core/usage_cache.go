package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	usageCacheFile     = "usage-cache.json"
	usageCacheLockFile = "usage-cache.lock"
	maxUsageCacheBytes = 2 << 20
)

// CachedAccountUsage stores non-sensitive quota snapshots per account key.
// It never stores credentials, tokens, or raw native stderr.
type CachedAccountUsage struct {
	Provider  string       `json:"provider"`
	Name      string       `json:"name"`
	Kind      AccountKind  `json:"kind"`
	Groups    []QuotaGroup `json:"groups,omitempty"`
	UpdatedAt time.Time    `json:"updatedAt"`
	Error     string       `json:"error,omitempty"`
}

type UsageCache struct {
	Version   int                           `json:"version"`
	UpdatedAt time.Time                     `json:"updatedAt,omitempty"`
	Entries   map[string]CachedAccountUsage `json:"entries"`
}

func NewUsageCache() UsageCache {
	return UsageCache{
		Version: 1,
		Entries: map[string]CachedAccountUsage{},
	}
}

func UsageCacheKey(provider string, kind AccountKind, name, dataDir string) string {
	switch kind {
	case AccountUnlinked:
		return provider + ":unlinked:" + CanonicalDir(dataDir)
	case AccountDefault:
		return provider + ":default"
	default:
		return provider + ":reg:" + name
	}
}

func (s *Store) ReadUsageCache() (UsageCache, error) {
	path := filepath.Join(s.Root, usageCacheFile)
	if err := PrivatePath(path, false); err != nil {
		if os.IsNotExist(err) {
			return NewUsageCache(), nil
		}
		return NewUsageCache(), err
	}
	info, err := os.Stat(path)
	if err != nil {
		return NewUsageCache(), err
	}
	if info.Size() > maxUsageCacheBytes {
		return NewUsageCache(), errors.New("usage-cache.json exceeds 2 MiB limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return NewUsageCache(), err
	}
	defer func() { _ = f.Close() }()
	var cache UsageCache
	dec := json.NewDecoder(io.LimitReader(f, maxUsageCacheBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cache); err != nil {
		return NewUsageCache(), errors.New("invalid usage-cache.json")
	}
	if cache.Version != 1 {
		return NewUsageCache(), errors.New("unsupported usage-cache version")
	}
	if cache.Entries == nil {
		cache.Entries = map[string]CachedAccountUsage{}
	}
	return cache, nil
}

func (s *Store) UpdateUsageCache(ctx context.Context, fn func(*UsageCache) error) error {
	ctx, cancel := LockContext(ctx)
	defer cancel()
	release, err := TakeLock(ctx, filepath.Join(s.Root, usageCacheLockFile))
	if err != nil {
		return err
	}
	defer release()
	cache, err := s.ReadUsageCache()
	if err != nil {
		// Usage cache is non-authoritative; reset only if unreadable/corrupt when writing fresh cache.
		cache = NewUsageCache()
	}
	if err := fn(&cache); err != nil {
		return err
	}
	cache.Version = 1
	if cache.Entries == nil {
		cache.Entries = map[string]CachedAccountUsage{}
	}
	b, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(s.Root, usageCacheFile), append(b, '\n'))
}
