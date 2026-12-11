package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type QuotaBucket struct {
	Name              string    `json:"name"`
	Window            string    `json:"window"`
	RemainingFraction float64   `json:"remainingFraction"`
	ResetTime         time.Time `json:"resetTime,omitempty"`
}

type QuotaGroup struct {
	Name    string        `json:"name"`
	Buckets []QuotaBucket `json:"buckets"`
}

func ParseAgyUsage(body []byte) ([]QuotaGroup, error) {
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
	groups := make([]QuotaGroup, 0, len(raw.Command.Data.Groups))
	for _, group := range raw.Command.Data.Groups {
		if group.Name == "" || len(group.Buckets) == 0 || len(group.Buckets) > 32 {
			return nil, errors.New("native Antigravity quota format unavailable")
		}
		parsed := QuotaGroup{Name: CleanQuotaLabel(group.Name)}
		for _, bucket := range group.Buckets {
			if bucket.Name == "" || bucket.Window == "" || bucket.RemainingFraction == nil || *bucket.RemainingFraction < 0 || *bucket.RemainingFraction > 1 {
				return nil, errors.New("native Antigravity quota format unavailable")
			}
			item := QuotaBucket{Name: CleanQuotaLabel(bucket.Name), Window: CleanQuotaLabel(bucket.Window), RemainingFraction: *bucket.RemainingFraction}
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

func CleanQuotaLabel(s string) string {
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

func AgyUsageRoot(ctx context.Context, env []string, p Adapter, native, root string) ([]QuotaGroup, error) {
	if err := p.CheckSettings(root); err != nil {
		return nil, err
	}
	procEnv, err := p.Environment(env, root)
	if err != nil {
		return nil, err
	}
	credential, err := p.CredentialPath(root, procEnv)
	if err != nil || PrivatePath(credential, false) != nil {
		return nil, errors.New("native credential unavailable or unsafe")
	}
	if filepath.Dir(credential) != root {
		if err := p.CheckSettings(filepath.Dir(credential)); err != nil {
			return nil, err
		}
	}
	args, err := p.NativeArgs(root, procEnv, []string{"usage", "--json"})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, native, args...)
	command.Env = procEnv
	command.Stderr = io.Discard // Native errors can contain account or credential details.
	var output quotaOutput
	command.Stdout = &output
	if err := command.Run(); err != nil {
		return nil, errors.New("native usage check failed")
	}
	return ParseAgyUsage(output.Bytes())
}

func AgyUsage(ctx context.Context, s *Store, env []string, p Adapter, native string, prof Profile) ([]QuotaGroup, error) {
	root, err := s.ProfileRoot(prof)
	if err != nil {
		return nil, err
	}
	return AgyUsageRoot(ctx, env, p, native, root)
}

type codexRateLimitWindow struct {
	ResetsAt           *int64 `json:"resetsAt"`
	UsedPercent        *int   `json:"usedPercent"`
	WindowDurationMins *int64 `json:"windowDurationMins"`
}

type codexRateLimitSnapshot struct {
	LimitID   *string               `json:"limitId"`
	LimitName *string               `json:"limitName"`
	Primary   *codexRateLimitWindow `json:"primary"`
	Secondary *codexRateLimitWindow `json:"secondary"`
}

func parseCodexWindow(window *codexRateLimitWindow, defaultName string) (QuotaBucket, bool, error) {
	if window == nil {
		return QuotaBucket{}, false, nil
	}
	if window.UsedPercent == nil || *window.UsedPercent < 0 || *window.UsedPercent > 100 {
		return QuotaBucket{}, false, errors.New("native Codex quota format unavailable")
	}
	name := defaultName
	if window.WindowDurationMins != nil {
		switch {
		case *window.WindowDurationMins <= 360:
			name = "5h"
		case *window.WindowDurationMins >= 1440:
			name = "weekly"
		default:
			return QuotaBucket{}, false, nil
		}
	}
	bucket := QuotaBucket{
		Name:              name,
		Window:            name,
		RemainingFraction: float64(100-*window.UsedPercent) / 100.0,
	}
	if window.ResetsAt != nil && *window.ResetsAt > 0 {
		bucket.ResetTime = time.Unix(*window.ResetsAt, 0)
	}
	return bucket, true, nil
}

func parseCodexSnapshot(fallbackID string, snap codexRateLimitSnapshot) (QuotaGroup, error) {
	label := ""
	if snap.LimitName != nil {
		label = CleanQuotaLabel(strings.TrimSpace(*snap.LimitName))
	}
	if label == "" {
		id := fallbackID
		if snap.LimitID != nil && strings.TrimSpace(*snap.LimitID) != "" {
			id = strings.TrimSpace(*snap.LimitID)
		}
		if id == "" || id == "codex" {
			label = "Codex"
		} else {
			label = CleanQuotaLabel(id)
		}
	}
	var buckets []QuotaBucket
	for _, entry := range []struct {
		window *codexRateLimitWindow
		name   string
	}{
		{snap.Primary, "5h"},
		{snap.Secondary, "weekly"},
	} {
		bucket, ok, err := parseCodexWindow(entry.window, entry.name)
		if err != nil {
			return QuotaGroup{}, err
		}
		if ok {
			buckets = append(buckets, bucket)
		}
	}
	if len(buckets) == 0 {
		return QuotaGroup{}, errors.New("native Codex quota format unavailable")
	}
	return QuotaGroup{Name: label, Buckets: buckets}, nil
}

func ParseCodexUsage(body []byte) ([]QuotaGroup, error) {
	var raw struct {
		RateLimits          *codexRateLimitSnapshot           `json:"rateLimits"`
		RateLimitsByLimitID map[string]codexRateLimitSnapshot `json:"rateLimitsByLimitId"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("native Codex quota format unavailable")
	}
	if len(raw.RateLimitsByLimitID) > 0 {
		if len(raw.RateLimitsByLimitID) > 16 {
			return nil, errors.New("native Codex quota format unavailable")
		}
		keys := make([]string, 0, len(raw.RateLimitsByLimitID))
		for k := range raw.RateLimitsByLimitID {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i] == "codex" {
				return true
			}
			if keys[j] == "codex" {
				return false
			}
			return keys[i] < keys[j]
		})
		groups := make([]QuotaGroup, 0, len(keys))
		for _, k := range keys {
			group, err := parseCodexSnapshot(k, raw.RateLimitsByLimitID[k])
			if err != nil {
				return nil, err
			}
			groups = append(groups, group)
		}
		return groups, nil
	}
	if raw.RateLimits == nil {
		return nil, errors.New("native Codex quota format unavailable")
	}
	group, err := parseCodexSnapshot("codex", *raw.RateLimits)
	if err != nil {
		return nil, err
	}
	return []QuotaGroup{group}, nil
}

func readCodexRPCResponse(reader *bufio.Reader, targetID int, remaining *int) (json.RawMessage, error) {
	for {
		line, err := reader.ReadBytes('\n')
		*remaining -= len(line)
		if *remaining < 0 {
			return nil, errors.New("native quota output too large")
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var msg struct {
				ID     *int            `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(trimmed, &msg) == nil && msg.ID != nil && *msg.ID == targetID {
				if msg.Error != nil {
					return nil, errors.New("native usage check failed")
				}
				return msg.Result, nil
			}
		}
		if err != nil {
			return nil, errors.New("native usage check failed")
		}
	}
}

func CodexUsage(ctx context.Context, env []string, p Adapter, native, root string) ([]QuotaGroup, error) {
	if err := p.CheckSettings(root); err != nil {
		return nil, err
	}
	procEnv, err := p.Environment(env, root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, native, "app-server", "--stdio")
	command.Env = procEnv
	command.Stderr = io.Discard // Native errors can contain account or credential details.
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, errors.New("native usage check failed")
	}
	writeRPC := func(payload any) error {
		b, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		b = append(b, '\n')
		_, e = stdin.Write(b)
		return e
	}
	var result json.RawMessage
	var rpcErr error
	reader := bufio.NewReader(stdout)
	remaining := 1 << 20
	if err := writeRPC(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"clientInfo": map[string]string{
				"name":    "ais",
				"version": Version,
			},
		},
	}); err != nil {
		rpcErr = errors.New("native usage check failed")
	} else if _, err := readCodexRPCResponse(reader, 1, &remaining); err != nil {
		rpcErr = err
	} else if err := writeRPC(map[string]any{"jsonrpc": "2.0", "method": "initialized"}); err != nil {
		rpcErr = errors.New("native usage check failed")
	} else if err := writeRPC(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "account/rateLimits/read", "params": map[string]any{}}); err != nil {
		rpcErr = errors.New("native usage check failed")
	} else {
		result, rpcErr = readCodexRPCResponse(reader, 2, &remaining)
	}
	_ = stdin.Close()
	if rpcErr != nil {
		cancel()
		_ = command.Wait()
		return nil, rpcErr
	}
	if err := command.Wait(); err != nil {
		return nil, errors.New("native usage check failed")
	}
	return ParseCodexUsage(result)
}

const MaxUsageConcurrency = 8

type UsageTarget struct {
	Provider    string
	Name        string
	AccountName string
	Kind        AccountKind
	Identity    string
	Active      bool
	DataDir     string
	Probe       func() ([]QuotaGroup, error)
}

type UsageResult struct {
	Done   bool
	Groups []QuotaGroup
	Err    error
}

type UsageUpdate struct {
	Provider string
	IsCodex  bool
	Index    int
	Groups   []QuotaGroup
	Err      error
}

func AgyUsageTargets(ctx context.Context, s *Store, env []string, self string, group ProviderInventory) []UsageTarget {
	p, _ := AdapterFor("agy")
	defaultDir := ""
	hasDefault := false
	if group.Default != nil && group.Default.DataDir != "" {
		defaultDir = group.Default.DataDir
		hasDefault = PrivatePath(filepath.Join(defaultDir, "antigravity-oauth-token"), false) == nil
	} else if len(group.Registered) == 0 && len(group.Unlinked) == 0 {
		if home := EnvValue(env, "HOME"); home != "" {
			defaultDir = DefaultSourceRoot(s, env, home, p)
			hasDefault = PrivatePath(filepath.Join(defaultDir, "antigravity-oauth-token"), false) == nil
		}
	}
	if len(group.Registered) == 0 && len(group.Unlinked) == 0 && !hasDefault {
		return nil
	}
	native := ""
	setupError := p.Supported()
	if setupError == nil {
		native, setupError = FindNative("agy", EnvValue(env, "PATH"), self)
		if setupError == nil {
			setupError = p.CheckVersion(ctx, native)
		}
	}
	targets := make([]UsageTarget, 0, len(group.Registered)+len(group.Unlinked)+1)
	for _, entry := range group.Registered {
		prof := entry.Profile
		targets = append(targets, UsageTarget{
			Provider:    "agy",
			Name:        entry.Name,
			AccountName: entry.Name,
			Kind:        AccountRegistered,
			Identity:    entry.Email,
			Active:      entry.Active,
			DataDir:     entry.DataDir,
			Probe: func() ([]QuotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				return AgyUsage(ctx, s, env, p, native, prof)
			},
		})
	}
	if hasDefault {
		cleanEnv, _ := DefaultEnv(s, env, p)
		if cleanEnv == nil {
			cleanEnv = StripEnvKeys(env, p.EnvKey, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE")
		}
		defIdentity := ""
		defActive := false
		if group.Default != nil {
			defIdentity = group.Default.Email
			defActive = group.Default.Active
		} else {
			defIdentity = ResolveAccountIdentity(cleanEnv, EnvValue(env, "HOME"), "agy", defaultDir, true)
			defActive = true
		}
		targets = append(targets, UsageTarget{
			Provider:    "agy",
			Name:        "Original CLI",
			AccountName: "default",
			Kind:        AccountDefault,
			Identity:    defIdentity,
			Active:      defActive,
			DataDir:     defaultDir,
			Probe: func() ([]QuotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				return AgyUsageRoot(ctx, cleanEnv, p, native, defaultDir)
			},
		})
	}
	for _, entry := range group.Unlinked {
		dataDir := entry.DataDir
		targets = append(targets, UsageTarget{
			Provider:    "agy",
			Name:        entry.Name + " (unlinked)",
			AccountName: entry.Name,
			Kind:        AccountUnlinked,
			Identity:    entry.Email,
			Active:      false,
			DataDir:     dataDir,
			Probe: func() ([]QuotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				return AgyUsageRoot(ctx, env, p, native, dataDir)
			},
		})
	}
	return targets
}

func CodexUsageTargets(ctx context.Context, s *Store, home string, env []string, self string, st State, group ProviderInventory) []UsageTarget {
	p, _ := AdapterFor("codex")
	type codexCandidate struct {
		name        string
		accountName string
		kind        AccountKind
		identity    string
		active      bool
		dataDir     string
		root        func() (string, error)
	}
	var candidates []codexCandidate
	for _, entry := range group.Registered {
		prof := entry.Profile
		candidates = append(candidates, codexCandidate{
			name:        entry.Name,
			accountName: entry.Name,
			kind:        AccountRegistered,
			identity:    entry.Email,
			active:      entry.Active,
			dataDir:     entry.DataDir,
			root: func() (string, error) {
				root, err := s.ProfileRoot(prof)
				if err != nil {
					return "", err
				}
				resolved, _, err := CodexDataRoot(root, s.Root)
				return resolved, err
			},
		})
	}
	for _, entry := range group.Unlinked {
		label := entry.Name + " (unlinked)"
		active := false
		accountName := entry.Name
		kind := AccountUnlinked
		if entry.IsDefaultDir {
			kind = AccountDefault
			accountName = "default"
			if st.Active["codex"] == "" {
				label = "Original CLI"
				active = true
			} else {
				label = "Original CLI (unlinked)"
			}
		}
		dataDir := entry.DataDir
		candidates = append(candidates, codexCandidate{
			name:        label,
			accountName: accountName,
			kind:        kind,
			identity:    entry.Email,
			active:      active,
			dataDir:     dataDir,
			root: func() (string, error) {
				return dataDir, nil
			},
		})
	}
	if len(candidates) == 0 {
		defaultRoot := SourceRoot(env, home, p)
		if info, err := os.Lstat(defaultRoot); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			candidates = append(candidates, codexCandidate{
				name:        "Original CLI",
				accountName: "default",
				kind:        AccountDefault,
				identity:    ResolveAccountIdentity(env, home, "codex", defaultRoot, true),
				active:      true,
				dataDir:     defaultRoot,
				root: func() (string, error) {
					return defaultRoot, nil
				},
			})
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	native := ""
	setupError := p.Supported()
	if setupError == nil {
		native, setupError = FindNative("codex", EnvValue(env, "PATH"), self)
	}
	targets := make([]UsageTarget, 0, len(candidates))
	for _, cand := range candidates {
		targets = append(targets, UsageTarget{
			Provider:    "codex",
			Name:        cand.name,
			AccountName: cand.accountName,
			Kind:        cand.kind,
			Identity:    cand.identity,
			Active:      cand.active,
			DataDir:     cand.dataDir,
			Probe: func() ([]QuotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				root, err := cand.root()
				if err != nil {
					return nil, err
				}
				return CodexUsage(ctx, env, p, native, root)
			},
		})
	}
	return targets
}
