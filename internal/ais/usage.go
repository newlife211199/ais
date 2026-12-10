package ais

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type quotaBucket struct {
	Name              string
	Window            string
	RemainingFraction float64
	ResetTime         time.Time
}

type quotaGroup struct {
	Name    string
	Buckets []quotaBucket
}

func parseAgyUsage(body []byte) ([]quotaGroup, error) {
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
	groups := make([]quotaGroup, 0, len(raw.Command.Data.Groups))
	for _, group := range raw.Command.Data.Groups {
		if group.Name == "" || len(group.Buckets) == 0 || len(group.Buckets) > 32 {
			return nil, errors.New("native Antigravity quota format unavailable")
		}
		parsed := quotaGroup{Name: cleanQuotaLabel(group.Name)}
		for _, bucket := range group.Buckets {
			if bucket.Name == "" || bucket.Window == "" || bucket.RemainingFraction == nil || *bucket.RemainingFraction < 0 || *bucket.RemainingFraction > 1 {
				return nil, errors.New("native Antigravity quota format unavailable")
			}
			item := quotaBucket{Name: cleanQuotaLabel(bucket.Name), Window: cleanQuotaLabel(bucket.Window), RemainingFraction: *bucket.RemainingFraction}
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

func cleanQuotaLabel(s string) string {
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

func (a *app) agyUsageRoot(ctx context.Context, p adapter, native, root string) ([]quotaGroup, error) {
	if err := p.checkSettings(root); err != nil {
		return nil, err
	}
	env, err := p.environment(a.env, root)
	if err != nil {
		return nil, err
	}
	credential, err := p.credentialPath(root, env)
	if err != nil || privatePath(credential, false) != nil {
		return nil, errors.New("native credential unavailable or unsafe")
	}
	if filepath.Dir(credential) != root {
		if err := p.checkSettings(filepath.Dir(credential)); err != nil {
			return nil, err
		}
	}
	args, err := p.nativeArgs(root, env, []string{"usage", "--json"})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, native, args...)
	command.Env = env
	command.Stderr = io.Discard // Native errors can contain account or credential details.
	var output quotaOutput
	command.Stdout = &output
	if err := command.Run(); err != nil {
		return nil, errors.New("native usage check failed")
	}
	return parseAgyUsage(output.Bytes())
}

func (a *app) agyUsage(ctx context.Context, p adapter, native string, profile profile) ([]quotaGroup, error) {
	root, err := a.s.profileRoot(profile)
	if err != nil {
		return nil, err
	}
	return a.agyUsageRoot(ctx, p, native, root)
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

func parseCodexWindow(window *codexRateLimitWindow, defaultName string) (quotaBucket, bool, error) {
	if window == nil {
		return quotaBucket{}, false, nil
	}
	if window.UsedPercent == nil || *window.UsedPercent < 0 || *window.UsedPercent > 100 {
		return quotaBucket{}, false, errors.New("native Codex quota format unavailable")
	}
	name := defaultName
	if window.WindowDurationMins != nil {
		switch {
		case *window.WindowDurationMins <= 360:
			name = "5h"
		case *window.WindowDurationMins >= 1440:
			name = "weekly"
		default:
			return quotaBucket{}, false, nil
		}
	}
	bucket := quotaBucket{
		Name:              name,
		Window:            name,
		RemainingFraction: float64(100-*window.UsedPercent) / 100.0,
	}
	if window.ResetsAt != nil && *window.ResetsAt > 0 {
		bucket.ResetTime = time.Unix(*window.ResetsAt, 0)
	}
	return bucket, true, nil
}

func parseCodexSnapshot(fallbackID string, snap codexRateLimitSnapshot) (quotaGroup, error) {
	label := ""
	if snap.LimitName != nil {
		label = cleanQuotaLabel(strings.TrimSpace(*snap.LimitName))
	}
	if label == "" {
		id := fallbackID
		if snap.LimitID != nil && strings.TrimSpace(*snap.LimitID) != "" {
			id = strings.TrimSpace(*snap.LimitID)
		}
		if id == "" || id == "codex" {
			label = "Codex"
		} else {
			label = cleanQuotaLabel(id)
		}
	}
	var buckets []quotaBucket
	for _, entry := range []struct {
		window *codexRateLimitWindow
		name   string
	}{
		{snap.Primary, "5h"},
		{snap.Secondary, "weekly"},
	} {
		bucket, ok, err := parseCodexWindow(entry.window, entry.name)
		if err != nil {
			return quotaGroup{}, err
		}
		if ok {
			buckets = append(buckets, bucket)
		}
	}
	if len(buckets) == 0 {
		return quotaGroup{}, errors.New("native Codex quota format unavailable")
	}
	return quotaGroup{Name: label, Buckets: buckets}, nil
}

func parseCodexUsage(body []byte) ([]quotaGroup, error) {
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
		groups := make([]quotaGroup, 0, len(keys))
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
	return []quotaGroup{group}, nil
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

func (a *app) codexUsage(ctx context.Context, p adapter, native, root string) ([]quotaGroup, error) {
	if err := p.checkSettings(root); err != nil {
		return nil, err
	}
	env, err := p.environment(a.env, root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, native, "app-server", "--stdio")
	command.Env = env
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
	return parseCodexUsage(result)
}

func (a *app) agyUsageTargets(ctx context.Context, st state) []usageTarget {
	var profiles []profile
	for _, profile := range st.Profiles {
		if profile.Provider == "agy" {
			profiles = append(profiles, profile)
		}
	}
	unlinked := a.unlinkedAccounts(st, "agy")
	if len(profiles) == 0 && len(unlinked) == 0 {
		return nil
	}
	p, _ := adapterFor("agy")
	native := ""
	setupError := p.supported()
	if setupError == nil {
		var self string
		self, setupError = os.Executable()
		if setupError == nil {
			native, setupError = findNative("agy", envValue(a.env, "PATH"), self)
		}
		if setupError == nil {
			setupError = p.checkVersion(ctx, native)
		}
	}
	targets := make([]usageTarget, 0, len(profiles)+len(unlinked))
	for _, prof := range profiles {
		targets = append(targets, usageTarget{
			name:   prof.Name,
			active: st.Active["agy"] == prof.Name,
			probe: func() ([]quotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				return a.agyUsage(ctx, p, native, prof)
			},
		})
	}
	for _, acc := range unlinked {
		targets = append(targets, usageTarget{
			name:   acc.SuggestedName + " (unlinked)",
			active: false,
			probe: func() ([]quotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				return a.agyUsageRoot(ctx, p, native, acc.DataDir)
			},
		})
	}
	return targets
}

func (a *app) codexUsageTargets(ctx context.Context, st state) []usageTarget {
	var profiles []profile
	for _, prof := range st.Profiles {
		if prof.Provider == "codex" {
			profiles = append(profiles, prof)
		}
	}
	p, _ := adapterFor("codex")
	type codexCandidate struct {
		name   string
		active bool
		root   func() (string, error)
	}
	var candidates []codexCandidate
	for _, prof := range profiles {
		candidates = append(candidates, codexCandidate{
			name:   prof.Name,
			active: st.Active["codex"] == prof.Name,
			root: func() (string, error) {
				root, err := a.s.profileRoot(prof)
				if err != nil {
					return "", err
				}
				resolved, _, err := codexDataRoot(root, a.s.root)
				return resolved, err
			},
		})
	}
	defaultRoot := a.sourceRoot(p)
	defaultCanonical := canonicalDir(defaultRoot)
	for _, acc := range a.unlinkedAccounts(st, "codex") {
		label := acc.SuggestedName + " (unlinked)"
		active := false
		if canonicalDir(acc.DataDir) == defaultCanonical {
			if st.Active["codex"] == "" {
				label = "Original CLI"
				active = true
			} else {
				label = "Original CLI (unlinked)"
			}
		}
		candidates = append(candidates, codexCandidate{
			name:   label,
			active: active,
			root: func() (string, error) {
				return acc.DataDir, nil
			},
		})
	}
	if len(candidates) == 0 {
		if info, err := os.Lstat(defaultRoot); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			candidates = append(candidates, codexCandidate{
				name:   "Original CLI",
				active: true,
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
	setupError := p.supported()
	if setupError == nil {
		var self string
		self, setupError = os.Executable()
		if setupError == nil {
			native, setupError = findNative("codex", envValue(a.env, "PATH"), self)
		}
	}
	targets := make([]usageTarget, 0, len(candidates))
	for _, cand := range candidates {
		targets = append(targets, usageTarget{
			name:   cand.name,
			active: cand.active,
			probe: func() ([]quotaGroup, error) {
				if setupError != nil {
					return nil, setupError
				}
				root, err := cand.root()
				if err != nil {
					return nil, err
				}
				return a.codexUsage(ctx, p, native, root)
			},
		})
	}
	return targets
}

const maxUsageConcurrency = 8

type usageUpdate struct {
	isCodex bool
	index   int
	groups  []quotaGroup
	err     error
}

func (a *app) usage(ctx context.Context) error {
	st, err := a.s.read()
	if err != nil {
		return err
	}
	sortProfiles(st.Profiles)
	started := time.Now()
	colored := a.usageColorEnabled()
	agyTargets := a.agyUsageTargets(ctx, st)
	codexTargets := a.codexUsageTargets(ctx, st)
	agyResults := make([]usageResult, len(agyTargets))
	codexResults := make([]usageResult, len(codexTargets))
	total := len(agyTargets) + len(codexTargets)
	if total == 0 {
		_, writeErr := fmt.Fprint(a.out, renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults))
		return writeErr
	}

	sem := make(chan struct{}, maxUsageConcurrency)
	updates := make(chan usageUpdate, total)
	launch := func(isCodex bool, index int, target usageTarget) {
		go func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			groups, probeErr := target.probe()
			updates <- usageUpdate{isCodex: isCodex, index: index, groups: groups, err: probeErr}
		}()
	}
	for i, target := range agyTargets {
		launch(false, i, target)
	}
	for i, target := range codexTargets {
		launch(true, i, target)
	}

	view := ""
	compactProgress := false
	liveTTY := false
	if colored {
		rows, cols := terminalSize(a.out)
		initialDoc := renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults)
		docFits := (cols == 0 || cols >= 80) && (rows == 0 || strings.Count(initialDoc, "\n")+total*2 < rows)
		if docFits {
			liveTTY = true
			view = initialDoc
		} else {
			prog := renderUsageProgress(started, colored, agyTargets, agyResults, codexTargets, codexResults)
			if (cols == 0 || cols >= 40) && (rows == 0 || strings.Count(prog, "\n") < rows) {
				liveTTY = true
				compactProgress = true
				view = prog
			}
		}
		if liveTTY {
			if _, writeErr := fmt.Fprint(a.out, view); writeErr != nil {
				return writeErr
			}
		}
	}

	redraw := func(next string) error {
		if _, writeErr := fmt.Fprintf(a.out, "\r\x1b[%dA\x1b[0J%s", strings.Count(view, "\n"), next); writeErr != nil {
			return writeErr
		}
		view = next
		return nil
	}

	failed := false
	for range total {
		update := <-updates
		if update.err != nil {
			failed = true
		}
		res := usageResult{done: true, groups: update.groups, err: update.err}
		if update.isCodex {
			codexResults[update.index] = res
		} else {
			agyResults[update.index] = res
		}
		if liveTTY {
			var next string
			if compactProgress {
				next = renderUsageProgress(started, colored, agyTargets, agyResults, codexTargets, codexResults)
			} else {
				next = renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults)
			}
			if writeErr := redraw(next); writeErr != nil {
				return writeErr
			}
		}
	}

	finalDoc := renderUsageDocument(started, colored, agyTargets, agyResults, codexTargets, codexResults)
	if liveTTY {
		if compactProgress {
			if writeErr := redraw(finalDoc); writeErr != nil {
				return writeErr
			}
		}
	} else {
		if _, writeErr := fmt.Fprint(a.out, finalDoc); writeErr != nil {
			return writeErr
		}
	}
	if failed {
		return errors.New("one or more native usage checks failed")
	}
	return nil
}
