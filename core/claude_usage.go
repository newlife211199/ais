package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ClaudeUsageFile     = ".ais-claude-usage.json"
	claudeDefaultFile   = "claude-default-usage.json"
	claudeUsageCacheTTL = 3 * time.Minute
	claudePTYTimeout    = 12 * time.Second
)

// ClaudeUsageSnapshot persists non-secret Claude quota windows captured from statusLine or /usage PTY probes.
type ClaudeUsageSnapshot struct {
	Source    string       `json:"source"`
	UpdatedAt time.Time    `json:"updatedAt"`
	Groups    []QuotaGroup `json:"groups"`
}

// ClaudeUsageSnapshotPath returns the snapshot file path for a Claude profile or Original CLI.
func ClaudeUsageSnapshotPath(root, aisHome string) string {
	if root == "" {
		if aisHome == "" {
			return ""
		}
		return filepath.Join(aisHome, claudeDefaultFile)
	}
	if aisHome != "" {
		if resolved, _, err := ClaudeDataRoot(root, aisHome); err == nil && resolved != "" {
			root = resolved
		}
	}
	return filepath.Join(root, ClaudeUsageFile)
}

// ReadClaudeUsageSnapshot reads a persisted Claude quota snapshot if present and valid.
func ReadClaudeUsageSnapshot(path string) (ClaudeUsageSnapshot, bool) {
	if path == "" {
		return ClaudeUsageSnapshot{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ClaudeUsageSnapshot{}, false
	}
	var snap ClaudeUsageSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || len(snap.Groups) == 0 || snap.UpdatedAt.IsZero() {
		return ClaudeUsageSnapshot{}, false
	}
	return snap, true
}

// WriteClaudeUsageSnapshot atomically writes a non-secret Claude quota snapshot.
func WriteClaudeUsageSnapshot(path string, snap ClaudeUsageSnapshot) error {
	if path == "" {
		return errors.New("missing claude snapshot path")
	}
	if snap.UpdatedAt.IsZero() {
		snap.UpdatedAt = time.Now().UTC()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ais-claude-usage-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func claudeSnapshotFresh(snap ClaudeUsageSnapshot, now time.Time) bool {
	if len(snap.Groups) == 0 || snap.UpdatedAt.IsZero() {
		return false
	}
	if now.Sub(snap.UpdatedAt) > claudeUsageCacheTTL {
		return false
	}
	for _, g := range snap.Groups {
		for _, b := range g.Buckets {
			if !b.ResetTime.IsZero() && b.ResetTime.After(snap.UpdatedAt) && now.After(b.ResetTime) {
				return false
			}
		}
	}
	return true
}

// ParseClaudeStatusLine decodes Claude Code statusLine stdin JSON rate_limits into AIS quota groups.
func ParseClaudeStatusLine(data []byte, now time.Time) ([]QuotaGroup, bool, error) {
	type rateWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
		ResetsAt       *float64 `json:"resets_at"`
	}
	var payload struct {
		RateLimits *struct {
			FiveHour *rateWindow `json:"five_hour"`
			SevenDay *rateWindow `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, false, err
	}
	if payload.RateLimits == nil {
		return nil, false, nil
	}
	var buckets []QuotaBucket
	addWindow := func(name, window string, w *rateWindow) {
		if w == nil || w.UsedPercentage == nil {
			return
		}
		rem := clampFraction(1 - (*w.UsedPercentage / 100.0))
		b := QuotaBucket{
			Name:              name,
			Window:            window,
			RemainingFraction: rem,
		}
		if w.ResetsAt != nil && *w.ResetsAt > 0 {
			b.ResetTime = time.Unix(int64(*w.ResetsAt), 0).UTC()
		}
		buckets = append(buckets, b)
	}
	addWindow("5h", "5h", payload.RateLimits.FiveHour)
	addWindow("weekly", "weekly", payload.RateLimits.SevenDay)
	if len(buckets) == 0 {
		return nil, false, nil
	}
	_ = now
	return []QuotaGroup{{Name: "Claude", Buckets: buckets}}, true, nil
}

var (
	ansiCSIPattern   = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSCPattern   = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiOtherPattern = regexp.MustCompile(`\x1b[@-Z\\-_]`)
	claudePctPattern = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*%\s*(used|left|remaining)`)
	claudeResetLine  = regexp.MustCompile(`(?i)\bresets?\s+(.+)$`)
	claudeDurPart    = regexp.MustCompile(`(?i)(\d+)\s*([dhms])`)
	claudeTZPattern  = regexp.MustCompile(`\(([^)]+)\)\s*$`)
)

func stripClaudeANSI(s string) string {
	s = ansiOSCPattern.ReplaceAllString(s, "")
	s = ansiCSIPattern.ReplaceAllString(s, "")
	s = ansiOtherPattern.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func clampFraction(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*10000) / 10000
}

// ParseClaudeUsage parses text captured from `claude` interactive `/usage` screen-reader/TUI output.
func ParseClaudeUsage(raw string, now time.Time) ([]QuotaGroup, error) {
	clean := stripClaudeANSI(raw)
	lowerClean := strings.ToLower(clean)

	groupBuckets := map[string][]QuotaBucket{}
	groupOrder := []string{}
	addGroupBucket := func(groupName string, b QuotaBucket) int {
		if _, ok := groupBuckets[groupName]; !ok {
			groupOrder = append(groupOrder, groupName)
		}
		groupBuckets[groupName] = append(groupBuckets[groupName], b)
		return len(groupBuckets[groupName]) - 1
	}

	var curGroup string
	var curWindow string
	var curName string
	lastGroup := ""
	lastIdx := -1

	lines := strings.Split(clean, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)

		switch {
		case strings.Contains(lower, "current session"):
			curGroup, curWindow, curName = "Claude", "5h", "5h"
		case strings.Contains(lower, "current week"):
			curWindow, curName = "weekly", "weekly"
			switch {
			case strings.Contains(lower, "sonnet"):
				curGroup = "Claude (Sonnet)"
			case strings.Contains(lower, "opus"):
				curGroup = "Claude (Opus)"
			case strings.Contains(lower, "haiku"):
				curGroup = "Claude (Haiku)"
			default:
				curGroup = "Claude"
			}
		}

		if curWindow != "" {
			if m := claudePctPattern.FindStringSubmatch(line); len(m) == 3 {
				pct, err := strconv.ParseFloat(m[1], 64)
				if err == nil {
					rem := pct / 100.0
					if strings.EqualFold(m[2], "used") {
						rem = 1.0 - rem
					}
					rem = clampFraction(rem)
					idx := addGroupBucket(curGroup, QuotaBucket{
						Name:              curName,
						Window:            curWindow,
						RemainingFraction: rem,
					})
					lastGroup = curGroup
					lastIdx = idx
				}
			}
		}

		if lastGroup != "" && lastIdx >= 0 {
			if m := claudeResetLine.FindStringSubmatch(line); len(m) == 2 {
				if rt := parseClaudeResetTime(m[1], now); !rt.IsZero() {
					groupBuckets[lastGroup][lastIdx].ResetTime = rt
				}
			}
		}
	}

	if len(groupOrder) == 0 {
		switch {
		case strings.Contains(lowerClean, "only available") || strings.Contains(lowerClean, "subscription"):
			return nil, errors.New("claude /usage is only available for Claude subscription accounts")
		case strings.Contains(lowerClean, "not logged in") || strings.Contains(lowerClean, "please sign in"):
			return nil, errors.New("claude account not authenticated with claude.ai")
		case strings.Contains(lowerClean, "failed to load usage") || strings.Contains(lowerClean, "rate limit"):
			return nil, errors.New("claude /usage failed to load quota details")
		default:
			return nil, errors.New("no claude quota windows found in /usage output")
		}
	}

	groups := make([]QuotaGroup, 0, len(groupOrder))
	for _, gName := range groupOrder {
		groups = append(groups, QuotaGroup{
			Name:    gName,
			Buckets: groupBuckets[gName],
		})
	}
	return groups, nil
}

func parseClaudeResetTime(spec string, now time.Time) time.Time {
	s := strings.TrimSpace(spec)
	if s == "" {
		return time.Time{}
	}
	loc := now.Location()
	if loc == nil {
		loc = time.UTC
	}
	if m := claudeTZPattern.FindStringSubmatchIndex(s); len(m) == 4 {
		tzName := strings.TrimSpace(s[m[2]:m[3]])
		if loaded, err := time.LoadLocation(tzName); err == nil {
			loc = loaded
		}
		s = strings.TrimSpace(s[:m[0]])
	}

	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "in ") {
		parts := claudeDurPart.FindAllStringSubmatch(lower[3:], -1)
		if len(parts) > 0 {
			var d time.Duration
			for _, p := range parts {
				n, err := strconv.Atoi(p[1])
				if err != nil {
					continue
				}
				switch strings.ToLower(p[2]) {
				case "d":
					d += time.Duration(n) * 24 * time.Hour
				case "h":
					d += time.Duration(n) * time.Hour
				case "m":
					d += time.Duration(n) * time.Minute
				case "s":
					d += time.Duration(n) * time.Second
				}
			}
			if d > 0 {
				return now.Add(d).UTC()
			}
		}
	}

	normalized := strings.ReplaceAll(s, " at ", ", ")
	normalized = strings.ReplaceAll(normalized, " AT ", ", ")
	ref := now.In(loc)

	dateLayouts := []string{"Jan 2, 3:04pm", "Jan 2, 3pm", "Jan 2, 15:04", "Jan 2 3:04pm", "Jan 2 3pm"}
	for _, layout := range dateLayouts {
		if parsed, err := time.ParseInLocation(layout, normalized, loc); err == nil {
			candidate := time.Date(ref.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(), 0, 0, loc)
			if candidate.Before(ref.Add(-180 * 24 * time.Hour)) {
				candidate = candidate.AddDate(1, 0, 0)
			} else if candidate.After(ref.Add(180 * 24 * time.Hour)) {
				candidate = candidate.AddDate(-1, 0, 0)
			}
			return candidate.UTC()
		}
	}

	timeLayouts := []string{"3:04pm", "3pm", "15:04"}
	for _, layout := range timeLayouts {
		if parsed, err := time.ParseInLocation(layout, normalized, loc); err == nil {
			candidate := time.Date(ref.Year(), ref.Month(), ref.Day(), parsed.Hour(), parsed.Minute(), 0, 0, loc)
			if candidate.Before(ref.Add(-time.Minute)) {
				candidate = candidate.AddDate(0, 0, 1)
			}
			return candidate.UTC()
		}
	}

	return time.Time{}
}

// ClaudeUsage reads fresh cached Claude quota or probes `/usage` via isolated PTY using the official `claude` CLI.
func ClaudeUsage(ctx context.Context, env []string, p Adapter, native, root, aisHome string) ([]QuotaGroup, error) {
	snapPath := ClaudeUsageSnapshotPath(root, aisHome)
	now := time.Now().UTC()
	if snap, ok := ReadClaudeUsageSnapshot(snapPath); ok && claudeSnapshotFresh(snap, now) {
		return snap.Groups, nil
	}

	if native == "" {
		found, err := FindNative(p.ID, EnvValue(env, "PATH"), "")
		if err != nil {
			return nil, err
		}
		native = found
	}

	var procEnv []string
	var err error
	if root == "" {
		procEnv = StripEnvKeys(env, p.EnvKey)
	} else {
		procEnv, err = p.Environment(env, root)
		if err != nil {
			return nil, err
		}
	}

	if !p.LoggedIn(ctx, native, procEnv) {
		return nil, errors.New("claude account not authenticated with claude.ai")
	}

	groups, err := runClaudePTYUsage(ctx, native, procEnv)
	if err != nil {
		return nil, err
	}
	if snapPath != "" {
		_ = WriteClaudeUsageSnapshot(snapPath, ClaudeUsageSnapshot{
			Source:    "pty",
			UpdatedAt: time.Now().UTC(),
			Groups:    groups,
		})
	}
	return groups, nil
}

func runClaudePTYUsage(ctx context.Context, binary string, procEnv []string) ([]QuotaGroup, error) {
	workDir, err := os.MkdirTemp("", "ais-claude-usage-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	master, slave, err := openPTY(40, 120)
	if err != nil {
		return nil, err
	}
	var masterOnce sync.Once
	closeMaster := func() {
		masterOnce.Do(func() {
			_ = master.Close()
		})
	}
	defer closeMaster()

	runCtx, cancel := context.WithTimeout(ctx, claudePTYTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, binary,
		"--ax-screen-reader",
		"--safe-mode",
		"--strict-mcp-config",
		"--no-chrome",
		"--setting-sources", "user",
	)
	cmd.Env = procEnv
	cmd.Dir = workDir
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = ptyProcAttr()

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		return nil, err
	}
	_ = slave.Close()

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}

	var (
		mu       sync.Mutex
		buf      bytes.Buffer
		eof      bool
		readErr  error
		updateCh = make(chan struct{}, 1)
		doneCh   = make(chan struct{})
	)
	go func() {
		defer close(doneCh)
		chunk := make([]byte, 4096)
		for {
			n, rErr := master.Read(chunk)
			if n > 0 {
				mu.Lock()
				if buf.Len() < 256*1024 {
					buf.Write(chunk[:n])
				}
				mu.Unlock()
				select {
				case updateCh <- struct{}{}:
				default:
				}
			}
			if rErr != nil {
				mu.Lock()
				eof = true
				if !errors.Is(rErr, io.EOF) {
					readErr = rErr
				}
				mu.Unlock()
				select {
				case updateCh <- struct{}{}:
				default:
				}
				return
			}
		}
	}()

	waitExited := func() {
		exited := make(chan error, 1)
		go func() {
			exited <- cmd.Wait()
		}()
		select {
		case <-exited:
		case <-time.After(300 * time.Millisecond):
			killProcessGroup(pid)
			closeMaster()
			<-exited
		}
		closeMaster()
		<-doneCh
	}

	started := time.Now()
	trustSent := false
	usageSent := false
	retryEnter := false
	var lastAction time.Time
	var usageSentAt time.Time
	var firstParsedAt time.Time
	var parsedGroups []QuotaGroup

	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()

	for {
		mu.Lock()
		raw := buf.String()
		isEOF := eof
		_ = readErr
		mu.Unlock()

		clean := stripClaudeANSI(raw)
		lower := strings.ToLower(clean)

		if !trustSent && strings.Contains(lower, "trust") &&
			(strings.Contains(lower, "folder") || strings.Contains(lower, "workspace") || strings.Contains(lower, "enter to confirm")) {
			_, _ = master.Write([]byte("\r"))
			trustSent = true
			lastAction = time.Now()
		} else if !usageSent && len(clean) > 0 &&
			(!trustSent || time.Since(lastAction) > 150*time.Millisecond) &&
			(strings.Contains(clean, ">") || strings.Contains(clean, "❯") ||
				strings.Contains(lower, "welcome") || strings.Contains(lower, "claude") ||
				time.Since(started) > 300*time.Millisecond) {
			_, _ = master.Write([]byte("/usage\r"))
			usageSent = true
			usageSentAt = time.Now()
		} else if usageSent {
			if groups, err := ParseClaudeUsage(clean, time.Now().UTC()); err == nil {
				parsedGroups = groups
				if firstParsedAt.IsZero() {
					firstParsedAt = time.Now()
				}
				hasBoth := hasWindow(groups, "5h") && hasWindow(groups, "weekly")
				if hasBoth || time.Since(firstParsedAt) > 250*time.Millisecond || isEOF {
					_, _ = master.Write([]byte("/exit\r"))
					waitExited()
					return parsedGroups, nil
				}
			} else {
				if strings.Contains(lower, "only available") || strings.Contains(lower, "not logged in") || strings.Contains(lower, "please sign in") {
					killProcessGroup(pid)
					waitExited()
					return nil, err
				}
				if !retryEnter && time.Since(usageSentAt) > 700*time.Millisecond &&
					!strings.Contains(lower, "current session") && !strings.Contains(lower, "current week") {
					_, _ = master.Write([]byte("\r"))
					retryEnter = true
				}
			}
		}

		if isEOF {
			waitExited()
			if len(parsedGroups) > 0 {
				return parsedGroups, nil
			}
			if groups, err := ParseClaudeUsage(clean, time.Now().UTC()); err == nil {
				return groups, nil
			} else {
				return nil, fmt.Errorf("claude PTY exited before /usage completed: %w", err)
			}
		}

		select {
		case <-runCtx.Done():
			killProcessGroup(pid)
			waitExited()
			if len(parsedGroups) > 0 {
				return parsedGroups, nil
			}
			return nil, fmt.Errorf("claude /usage timed out: %w", runCtx.Err())
		case <-updateCh:
		case <-ticker.C:
		}
	}
}

func hasWindow(groups []QuotaGroup, window string) bool {
	for _, g := range groups {
		for _, b := range g.Buckets {
			if b.Window == window {
				return true
			}
		}
	}
	return false
}

// ClaudeUsageTargets enumerates active and discovered Claude Code profiles that can report usage.
func ClaudeUsageTargets(ctx context.Context, s *Store, home string, env []string, self string, st State, group ProviderInventory) []UsageTarget {
	p, err := AdapterFor("claude")
	if err != nil {
		return nil
	}
	aisHome := ""
	if s != nil {
		aisHome = s.Root
	}
	native, nativeErr := FindNative(p.ID, EnvValue(env, "PATH"), self)

	var targets []UsageTarget
	for _, r := range group.Registered {
		entry := r
		targets = append(targets, UsageTarget{
			Provider:    "claude",
			Name:        entry.Name,
			AccountName: entry.Name,
			Kind:        AccountRegistered,
			Identity:    entry.Email,
			Active:      entry.Active,
			DataDir:     entry.DataDir,
			Probe: func() ([]QuotaGroup, error) {
				if nativeErr != nil {
					if snap, ok := ReadClaudeUsageSnapshot(ClaudeUsageSnapshotPath(entry.DataDir, aisHome)); ok && claudeSnapshotFresh(snap, time.Now().UTC()) {
						return snap.Groups, nil
					}
					return nil, nativeErr
				}
				return ClaudeUsage(ctx, env, p, native, entry.DataDir, aisHome)
			},
		})
	}
	for _, u := range group.Unlinked {
		entry := u
		if !entry.PermissionOK {
			continue
		}
		label := entry.Name + " (unlinked)"
		active := false
		accountName := entry.Name
		kind := AccountUnlinked
		root := entry.DataDir
		targetEnv := env
		if entry.IsDefaultDir {
			kind = AccountDefault
			accountName = "default"
			root = ""
			if baseEnv, envErr := DefaultEnv(s, env, p); envErr == nil {
				targetEnv = baseEnv
			} else {
				targetEnv = StripEnvKeys(env, p.EnvKey)
			}
			if st.Active["claude"] == "" {
				label = "Original CLI"
				active = true
			} else {
				label = "Original CLI (unlinked)"
			}
		}
		targets = append(targets, UsageTarget{
			Provider:    "claude",
			Name:        label,
			AccountName: accountName,
			Kind:        kind,
			Identity:    entry.Email,
			Active:      active,
			DataDir:     entry.DataDir,
			Probe: func() ([]QuotaGroup, error) {
				if nativeErr != nil {
					if snap, ok := ReadClaudeUsageSnapshot(ClaudeUsageSnapshotPath(root, aisHome)); ok && claudeSnapshotFresh(snap, time.Now().UTC()) {
						return snap.Groups, nil
					}
					return nil, nativeErr
				}
				return ClaudeUsage(ctx, targetEnv, p, native, root, aisHome)
			},
		})
	}
	return targets
}
