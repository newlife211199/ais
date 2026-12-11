package core

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseClaudeStatusLine(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	reset5h := now.Add(3 * time.Hour).Unix()
	resetWeek := now.Add(72 * time.Hour).Unix()

	groups, ok, err := ParseClaudeStatusLine([]byte(`{
		"model": {"id": "claude-sonnet-4-6"},
		"rate_limits": {
			"five_hour": {"used_percentage": 22.5, "resets_at": ` + int64Str(reset5h) + `},
			"seven_day": {"used_percentage": 40, "resets_at": ` + int64Str(resetWeek) + `}
		}
	}`), now)
	if err != nil {
		t.Fatalf("ParseClaudeStatusLine error: %v", err)
	}
	if !ok {
		t.Fatal("expected ok=true")
	}
	if len(groups) != 1 || groups[0].Name != "Claude" {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	if len(groups[0].Buckets) != 2 {
		t.Fatalf("expected 2 buckets, got %+v", groups[0].Buckets)
	}
	b5 := groups[0].Buckets[0]
	if b5.Window != "5h" || b5.RemainingFraction != 0.775 || b5.ResetTime.Unix() != reset5h {
		t.Fatalf("unexpected 5h bucket: %+v", b5)
	}
	bw := groups[0].Buckets[1]
	if bw.Window != "weekly" || bw.RemainingFraction != 0.60 || bw.ResetTime.Unix() != resetWeek {
		t.Fatalf("unexpected weekly bucket: %+v", bw)
	}

	// Single bucket + out-of-range clamping.
	groups, ok, err = ParseClaudeStatusLine([]byte(`{
		"rate_limits": {
			"five_hour": {"used_percentage": 120}
		}
	}`), now)
	if err != nil || !ok || len(groups) != 1 || len(groups[0].Buckets) != 1 {
		t.Fatalf("unexpected single bucket result: groups=%+v ok=%v err=%v", groups, ok, err)
	}
	if groups[0].Buckets[0].RemainingFraction != 0 {
		t.Fatalf("expected clamped 0, got %v", groups[0].Buckets[0].RemainingFraction)
	}

	// Missing rate_limits is ignored cleanly.
	groups, ok, err = ParseClaudeStatusLine([]byte(`{"session_id":"abc"}`), now)
	if err != nil || ok || len(groups) != 0 {
		t.Fatalf("expected ignored empty payload, got groups=%+v ok=%v err=%v", groups, ok, err)
	}

	// Invalid JSON returns error.
	if _, _, err := ParseClaudeStatusLine([]byte(`{bad`), now); err == nil {
		t.Fatal("expected JSON syntax error")
	}
}

func TestParseClaudeUsageVariants(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	t.Run("screen reader used percentage and sonnet weekly", func(t *testing.T) {
		raw := "\x1b[2J\x1b[HSettings: Status Config \x1b[1mUsage\x1b[0m\r\n" +
			"Current session\r\n" +
			"18% used\r\n" +
			"Resets in 2h 15m\r\n\r\n" +
			"Current week (all models)\r\n" +
			"35.5% used\r\n" +
			"Resets Dec 18, 10:00am (UTC)\r\n\r\n" +
			"Current week (Sonnet only)\r\n" +
			"12% used\r\n" +
			"Resets Dec 18 at 10am (UTC)\r\n"

		groups, err := ParseClaudeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseClaudeUsage error: %v", err)
		}
		if len(groups) != 2 {
			t.Fatalf("expected 2 groups (Claude + Sonnet), got %+v", groups)
		}
		main := groups[0]
		if main.Name != "Claude" || len(main.Buckets) != 2 {
			t.Fatalf("unexpected main group: %+v", main)
		}
		if main.Buckets[0].Window != "5h" || main.Buckets[0].RemainingFraction != 0.82 {
			t.Fatalf("unexpected 5h bucket: %+v", main.Buckets[0])
		}
		expectedReset5h := now.Add(2*time.Hour + 15*time.Minute)
		if !main.Buckets[0].ResetTime.Equal(expectedReset5h) {
			t.Fatalf("5h reset = %v, want %v", main.Buckets[0].ResetTime, expectedReset5h)
		}
		if main.Buckets[1].Window != "weekly" || main.Buckets[1].RemainingFraction != 0.645 {
			t.Fatalf("unexpected weekly bucket: %+v", main.Buckets[1])
		}
		expectedWeek := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
		if !main.Buckets[1].ResetTime.Equal(expectedWeek) {
			t.Fatalf("weekly reset = %v, want %v", main.Buckets[1].ResetTime, expectedWeek)
		}
		sonnet := groups[1]
		if sonnet.Name != "Claude (Sonnet)" || len(sonnet.Buckets) != 1 || sonnet.Buckets[0].Window != "weekly" || sonnet.Buckets[0].RemainingFraction != 0.88 {
			t.Fatalf("unexpected sonnet group: %+v", sonnet)
		}
	})

	t.Run("percent left and clock time reset", func(t *testing.T) {
		raw := "Current session: 70% left\nResets 4:59pm (UTC)\nCurrent week (all models): 55% remaining\nResets 11:00pm (UTC)\n"
		groups, err := ParseClaudeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseClaudeUsage error: %v", err)
		}
		if len(groups) != 1 || len(groups[0].Buckets) != 2 {
			t.Fatalf("unexpected groups: %+v", groups)
		}
		if groups[0].Buckets[0].RemainingFraction != 0.70 {
			t.Fatalf("5h remaining = %v", groups[0].Buckets[0].RemainingFraction)
		}
		if groups[0].Buckets[1].RemainingFraction != 0.55 {
			t.Fatalf("weekly remaining = %v", groups[0].Buckets[1].RemainingFraction)
		}
		wantClock := time.Date(2026, 12, 11, 16, 59, 0, 0, time.UTC)
		if !groups[0].Buckets[0].ResetTime.Equal(wantClock) {
			t.Fatalf("reset clock = %v, want %v", groups[0].Buckets[0].ResetTime, wantClock)
		}
	})

	t.Run("unparseable or unsupported text", func(t *testing.T) {
		if _, err := ParseClaudeUsage("/usage is only available for Claude subscription plans.", now); err == nil {
			t.Fatal("expected error for unsupported plan message")
		}
	})
}

func TestClaudeUsageSnapshotCacheFreshness(t *testing.T) {
	aisHome := t.TempDir()
	profileRoot := t.TempDir()

	// Path separation: native uses aisHome, managed uses profileRoot.
	nativePath := ClaudeUsageSnapshotPath("", aisHome)
	if !strings.HasPrefix(nativePath, aisHome) || !strings.HasSuffix(nativePath, "claude-default-usage.json") {
		t.Fatalf("unexpected native snapshot path: %s", nativePath)
	}
	managedPath := ClaudeUsageSnapshotPath(profileRoot, aisHome)
	if managedPath != filepath.Join(profileRoot, ClaudeUsageFile) {
		t.Fatalf("unexpected managed snapshot path: %s", managedPath)
	}

	now := time.Now().UTC()
	snap := ClaudeUsageSnapshot{
		Source:    "statusline",
		UpdatedAt: now.Add(-30 * time.Second),
		Groups: []QuotaGroup{{
			Name: "Claude",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 0.91, ResetTime: now.Add(2 * time.Hour)},
				{Name: "weekly", Window: "weekly", RemainingFraction: 0.80, ResetTime: now.Add(48 * time.Hour)},
			},
		}},
	}
	if err := WriteClaudeUsageSnapshot(managedPath, snap); err != nil {
		t.Fatalf("WriteClaudeUsageSnapshot: %v", err)
	}

	// Put a failing fake claude binary in PATH to prove fresh cache skips auth/PTY execution.
	binDir := t.TempDir()
	fakeClaude := filepath.Join(binDir, "claude")
	if err := os.WriteFile(fakeClaude, []byte("#!/bin/sh\necho '{\"loggedIn\":true}'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + binDir + ":/usr/bin:/bin", "AIS_HOME=" + aisHome}
	p, _ := AdapterFor("claude")

	got, err := ClaudeUsage(context.Background(), env, p, "", profileRoot, aisHome)
	if err != nil {
		t.Fatalf("ClaudeUsage cache hit failed: %v", err)
	}
	if len(got) != 1 || got[0].Buckets[0].RemainingFraction != 0.91 {
		t.Fatalf("unexpected cached groups: %+v", got)
	}

	// Stale snapshot (older than cache TTL) triggers fallback; since fake binary fails, returns error.
	snap.UpdatedAt = now.Add(-10 * time.Minute)
	if err := WriteClaudeUsageSnapshot(managedPath, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := ClaudeUsage(context.Background(), env, p, "", profileRoot, aisHome); err == nil {
		t.Fatal("expected stale cache to trigger probe and fail on fake binary")
	}
}

func TestClaudeUsagePTYFallbackAndAuthCheck(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("PTY test requires darwin or linux")
	}

	aisHome := t.TempDir()
	profileRoot := t.TempDir()
	binDir := t.TempDir()
	traceFile := filepath.Join(t.TempDir(), "pty-trace.txt")

	fakeClaude := filepath.Join(binDir, "claude")
	script := `#!/bin/sh
if [ "$1" = "auth" ] && [ "$2" = "status" ]; then
  echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}'
  exit 0
fi
printf '%s\n' "$*" > "$TRACE_FILE"
python3 -c '
import sys, time
sys.stdout.write("Do you trust the files in this folder?\r\nEnter to confirm\r\n")
sys.stdout.flush()
line = sys.stdin.readline()
sys.stdout.write("Welcome to Claude Code\r\n> ")
sys.stdout.flush()
while True:
    cmd = sys.stdin.readline()
    if not cmd:
        break
    c = cmd.strip()
    if "/usage" in c:
        sys.stdout.write("Current session\r\n25% used\r\nResets in 1h 30m\r\n\r\nCurrent week (all models)\r\n40% used\r\nResets in 3d\r\n")
        sys.stdout.flush()
    elif "/exit" in c:
        break
'
`
	if err := os.WriteFile(fakeClaude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	env := []string{
		"PATH=" + binDir + ":/usr/bin:/bin:/opt/homebrew/bin",
		"AIS_HOME=" + aisHome,
		"TRACE_FILE=" + traceFile,
	}
	p, _ := AdapterFor("claude")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	groups, err := ClaudeUsage(ctx, env, p, fakeClaude, profileRoot, aisHome)
	if err != nil {
		t.Fatalf("ClaudeUsage PTY fallback failed: %v", err)
	}
	if len(groups) != 1 || len(groups[0].Buckets) != 2 {
		t.Fatalf("unexpected PTY groups: %+v", groups)
	}
	if groups[0].Buckets[0].RemainingFraction != 0.75 || groups[0].Buckets[1].RemainingFraction != 0.60 {
		t.Fatalf("unexpected PTY bucket fractions: %+v", groups[0].Buckets)
	}

	argsBytes, err := os.ReadFile(traceFile)
	if err != nil {
		t.Fatalf("expected PTY trace args file: %v", err)
	}
	argsStr := string(argsBytes)
	if !strings.Contains(argsStr, "--ax-screen-reader") || !strings.Contains(argsStr, "--safe-mode") {
		t.Fatalf("expected isolation flags in claude args, got %q", argsStr)
	}

	snap, ok := ReadClaudeUsageSnapshot(ClaudeUsageSnapshotPath(profileRoot, aisHome))
	if !ok || snap.Source != "pty" || len(snap.Groups) != 1 {
		t.Fatalf("expected persisted pty snapshot, got ok=%v snap=%+v", ok, snap)
	}

	// Logged-out account fails fast without invoking PTY.
	loggedOutScript := `#!/bin/sh
if [ "$1" = "auth" ] && [ "$2" = "status" ]; then
  echo '{"loggedIn":false,"authMethod":"none"}'
  exit 0
fi
echo "SHOULD_NOT_SPAWN_PTY" >&2
exit 99
`
	if err := os.WriteFile(fakeClaude, []byte(loggedOutScript), 0o755); err != nil {
		t.Fatal(err)
	}
	otherRoot := t.TempDir()
	_, err = ClaudeUsage(ctx, env, p, fakeClaude, otherRoot, aisHome)
	if err == nil || !strings.Contains(err.Error(), "not authenticated") {
		t.Fatalf("expected fast auth error, got %v", err)
	}
}

func int64Str(v int64) string {
	return strconv.FormatInt(v, 10)
}
