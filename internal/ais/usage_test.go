package ais

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleAgyUsage = `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.475,"reset_time":"2026-12-13T13:46:47Z"},{"name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.98}]},{"name":"Claude and GPT models","buckets":[{"name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1}]}]}}}`

func TestParseAgyUsageKeepsDistinctWindowsAndUnknownResets(t *testing.T) {
	groups, err := parseAgyUsage([]byte(sampleAgyUsage))
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || len(groups[0].Buckets) != 2 || groups[0].Buckets[0].RemainingFraction != 0.475 {
		t.Fatalf("wrong quota groups: %#v", groups)
	}
	if groups[0].Buckets[0].ResetTime.IsZero() || !groups[0].Buckets[1].ResetTime.IsZero() {
		t.Fatal("missing reset time should stay unknown")
	}
}

func TestParseAgyUsageRejectsInvalidOrCredentialLikeData(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"status":"ERROR","command":{"name":"usage","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"models","data":{"groups":[]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"G","buckets":[{"name":"W","remaining_fraction":1.2}]}]}}}`,
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"G","buckets":[{"name":"W","remaining_fraction":0.5,"reset_time":"bogus"}]}]}}}`,
	} {
		if _, err := parseAgyUsage([]byte(body)); err == nil {
			t.Fatalf("accepted invalid native usage: %s", body)
		}
	}
}

func TestUsageRunsNativeForEachAgyProfileWithoutChangingSelection(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$2" != usage ] || [ "$3" != --json ] || [ "$AGY_CLI_FORCE_FILE_TOKEN_STORAGE" != 1 ]; then exit 44; fi
if [ ! -f "$AIS_AGY_PROFILE_ROOT/antigravity-oauth-token" ]; then exit 45; fi
printf '%s\n' '`+sampleAgyUsage+`'
`)
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	for i, name := range []string{"google01", "google02"} {
		id := strings.Repeat(string(rune('a'+i)), 32)
		if err := a.s.Update(context.Background(), func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: name, ID: id})
			if i == 0 {
				st.Active["agy"] = name
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.Root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")
	}
	before, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"google01", "google02", "* active", "Gemini", "47.5%", "12/13", "5H LEFT", "WEEK LEFT", "CODEX", "CLAUDE CODE", "unavailable", "──────────", "█████░░░░░", "██████████"} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage missing %q: %s", want, got)
		}
	}
	if strings.Count(got, "\n") > 18 {
		t.Fatal("usage overview is too tall for a small terminal")
	}
	for _, line := range strings.Split(got, "\n") {
		if len([]rune(line)) > 82 {
			t.Fatalf("usage row wider than small terminal: %q", line)
		}
	}
	after, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil || string(after) != string(before) {
		t.Fatal("usage changed AIS selection")
	}
	if err := a.run(context.Background(), []string{"usage", "extra"}); err == nil {
		t.Fatal("usage accepted extra arguments")
	}
}

func TestUsageRowsUseReadablePlainTableAndQuotaColors(t *testing.T) {
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	groups := []quotaGroup{{Name: "Gemini Models", Buckets: []quotaBucket{
		{Name: "Five Hour Limit Remaining", Window: "5h", RemainingFraction: 0.9, ResetTime: now.Add(2 * time.Hour)},
		{Name: "Weekly Limit Remaining", Window: "weekly", RemainingFraction: 0.45, ResetTime: now.Add(3 * 24 * time.Hour)},
	}}, {Name: "Claude and GPT models", Buckets: []quotaBucket{
		{Name: "Five Hour Limit Remaining", Window: "5h", RemainingFraction: 0.1},
	}}}
	plain := usageProfileRows("agy2", true, groups, false, now)
	for _, want := range []string{"agy2 *", "Gemini", "Claude / GPT", "█████████░  90.0%", "█████░░░░░  45.0%", "█░░░░░░░░░  10.0%", "13:00", "12/13 11:00", "—"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("plain table missing %q: %s", want, plain)
		}
	}
	if strings.Contains(plain, "\x1b[") {
		t.Fatal("plain table contains ANSI escapes")
	}
	for _, line := range strings.Split(strings.TrimSuffix(plain, "\n"), "\n") {
		if strings.HasSuffix(line, " ") {
			t.Fatalf("usage row has trailing spaces: %q", line)
		}
	}
	colored := usageProfileRows("agy2", true, groups, true, now)
	for _, code := range []string{"\x1b[32m", "\x1b[33m", "\x1b[31m"} {
		if !strings.Contains(colored, code) {
			t.Fatalf("colored table missing %q", code)
		}
	}
	if strings.Contains(colored, "\x1b[1;37m") {
		t.Fatal("fixed bright white account text can disappear on light terminals")
	}
	longName := usageProfileRows("personal-account-2026", false, groups, true, now)
	if !strings.Contains(longName, "personal-account-2026") || strings.Contains(longName, "\x1b[1;32mpersonal-account-2026") {
		t.Fatal("long inactive account was hidden or marked active")
	}
}

func TestUsageFailureDoesNotExposeNativeOutput(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 1.5.27; exit 0; fi\necho SECRET-CREDENTIAL >&2\nexit 8\n")
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	id := strings.Repeat("a", 32)
	if err := a.s.Update(context.Background(), func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: "google01", ID: id})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(a.s.Root, "profiles", id)
	if err := privateDir(root); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")
	err := a.run(context.Background(), []string{"usage"})
	if err == nil || strings.Contains(out.String()+err.Error(), "SECRET-CREDENTIAL") {
		t.Fatalf("unsafe native failure: %v %s", err, out.String())
	}
}

const sampleCodexUsage = `{"rateLimits":{"limitId":"codex","limitName":null,"primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1796902315},"secondary":{"usedPercent":22,"windowDurationMins":10080,"resetsAt":1797429316}},"rateLimitsByLimitId":{"codex":{"limitId":"codex","limitName":null,"primary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1796902315},"secondary":{"usedPercent":22,"windowDurationMins":10080,"resetsAt":1797429316}},"codex_spark":{"limitId":"codex_spark","limitName":"Codex Spark","primary":{"usedPercent":65,"windowDurationMins":300,"resetsAt":1796902315},"secondary":null}}}`

func TestParseCodexUsageKeepsWindowsAndResets(t *testing.T) {
	groups, err := parseCodexUsage([]byte(sampleCodexUsage))
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Name != "Codex" || groups[1].Name != "Codex Spark" {
		t.Fatalf("unexpected codex groups: %#v", groups)
	}
	if len(groups[0].Buckets) != 2 || groups[0].Buckets[0].Window != "5h" || groups[0].Buckets[0].RemainingFraction != 1 {
		t.Fatalf("unexpected primary bucket: %#v", groups[0].Buckets)
	}
	if groups[0].Buckets[1].Window != "weekly" || groups[0].Buckets[1].RemainingFraction != 0.78 || groups[0].Buckets[1].ResetTime.Unix() != 1797429316 {
		t.Fatalf("unexpected secondary bucket: %#v", groups[0].Buckets[1])
	}
	if len(groups[1].Buckets) != 1 || groups[1].Buckets[0].RemainingFraction != 0.35 {
		t.Fatalf("unexpected spark bucket: %#v", groups[1].Buckets)
	}

	single, err := parseCodexUsage([]byte(`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":40}}}`))
	if err != nil || len(single) != 1 || single[0].Buckets[0].RemainingFraction != 0.6 || !single[0].Buckets[0].ResetTime.IsZero() {
		t.Fatalf("fallback single rateLimits failed: %#v, %v", single, err)
	}
}

func TestParseCodexUsageRejectsInvalidData(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"rateLimits":{"limitId":"codex"}}`,
		`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":-1}}}`,
		`{"rateLimits":{"limitId":"codex","primary":{"usedPercent":101}}}`,
		`{"rateLimits":{"limitId":"codex","primary":{"windowDurationMins":300}}}`,
	} {
		if _, err := parseCodexUsage([]byte(body)); err == nil {
			t.Fatalf("accepted invalid codex usage: %s", body)
		}
	}
}

func writeFakeCodexUsageScript(t *testing.T, bin string, bodyByRoot map[string]string, failStderr string) {
	t.Helper()
	var cases strings.Builder
	for root, body := range bodyByRoot {
		cases.WriteString("        \"" + root + "\") printf '{\"id\":2,\"result\":" + body + "}\\n' ;;\n")
	}
	errBranch := ""
	if failStderr != "" {
		errBranch = "echo '" + failStderr + "' >&2\nexit 8\n"
	}
	script := `#!/bin/sh
if [ "$1" != app-server ] || [ "$2" != --stdio ]; then exit 44; fi
` + errBranch + `while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"id":1,"result":{"codexHome":"%s"}}\n' "$CODEX_HOME"
      ;;
    *'"method":"account/rateLimits/read"'*)
      printf '{"method":"remoteControl/status/changed","params":{}}\n'
      case "$CODEX_HOME" in
` + cases.String() + `        *) printf '{"id":2,"error":{"code":-32600,"message":"codex account authentication required to read rate limits"}}\n' ;;
      esac
      exit 0
      ;;
  esac
done
`
	put(t, filepath.Join(bin, "codex"), script)
	if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestUsageRunsNativeForEachCodexProfileWithoutChangingSelection(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	roots := map[string]string{}
	for i, name := range []string{"work", "personal"} {
		id := strings.Repeat(string(rune('c'+i)), 32)
		if err := a.s.Update(context.Background(), func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "codex", Name: name, ID: id})
			if i == 0 {
				st.Active["codex"] = name
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.Root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			roots[root] = `{"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":10,"windowDurationMins":300},"secondary":{"usedPercent":25,"windowDurationMins":10080,"resetsAt":1797429316}}}}`
		} else {
			roots[root] = `{"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":60,"windowDurationMins":300},"secondary":{"usedPercent":80,"windowDurationMins":10080}}}}`
		}
	}
	writeFakeCodexUsageScript(t, bin, roots, "")
	before, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"CODEX  2 accounts", "work *", "personal", "90.0%", "75.0%", "40.0%", "20.0%", "CLAUDE CODE"} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "check /status or Settings > Usage") {
		t.Fatalf("CODEX unavailable placeholder still shown when CODEX section rendered: %s", got)
	}
	after, err := os.ReadFile(filepath.Join(a.s.Root, "state.json"))
	if err != nil || string(after) != string(before) {
		t.Fatal("usage changed AIS selection")
	}
}

func TestUsageFallsBackToDefaultCodexWhenNoProfilesRegistered(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	defaultRoot := filepath.Join(a.home, ".codex")
	if err := os.MkdirAll(defaultRoot, 0755); err != nil {
		t.Fatal(err)
	}
	writeFakeCodexUsageScript(t, bin, map[string]string{
		defaultRoot: `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":0,"windowDurationMins":300},"secondary":{"usedPercent":22,"windowDurationMins":10080}}}`,
	}, "")
	if err := a.run(context.Background(), []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"CODEX  1 accounts", "Original CLI *", "100.0%", "78.0%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("default codex usage missing %q: %s", want, got)
		}
	}
}

func TestUsageCodexFailureDoesNotExposeNativeOutput(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	writeFakeCodexUsageScript(t, bin, nil, "SECRET-CODEX-TOKEN")
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	id := strings.Repeat("e", 32)
	if err := a.s.Update(context.Background(), func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "codex", Name: "work", ID: id})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(filepath.Join(a.s.Root, "profiles", id)); err != nil {
		t.Fatal(err)
	}
	err := a.run(context.Background(), []string{"usage"})
	if err == nil || strings.Contains(out.String()+err.Error(), "SECRET-CODEX-TOKEN") {
		t.Fatalf("unsafe native failure: %v %s", err, out.String())
	}
	if !strings.Contains(out.String(), "unavailable  ·  run ais doctor") {
		t.Fatalf("failed codex account should mark unavailable: %s", out.String())
	}
}

func TestUsageIncludesUnlinkedDiscoveredCodexAndAgyWithoutDuplicates(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	bin := t.TempDir()
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}

	// Create 3 external Codex directories: default (~/.codex), ~/.codex-account-b (linked), ~/.codex-account-3 (unlinked).
	defDir := filepath.Join(a.home, ".codex")
	dirB := filepath.Join(a.home, ".codex-account-b")
	dir3 := filepath.Join(a.home, ".codex-account-3")
	for _, dir := range []string{defDir, dirB, dir3} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, "auth.json"), "{}")
	}
	put(t, filepath.Join(a.home, ".zshrc"), "alias codex2='CODEX_HOME=\"$HOME/.codex-account-b\" codex'\nalias codex3='CODEX_HOME=\"$HOME/.codex-account-3\" codex'\n")

	// Register dirB as "work_b" via --from so it must appear ONCE as "work_b *", not duplicated as codex2 (unlinked).
	put(t, filepath.Join(bin, "codex"), `#!/bin/sh
if [ "$1" = --version ]; then echo codex-cli 0.172.0; exit 0; fi
if [ "$1" = login ] && [ "$2" = status ]; then echo "Logged in using ChatGPT"; exit 0; fi
if [ "$1" != app-server ] || [ "$2" != --stdio ]; then exit 44; fi
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*) printf '{"id":1,"result":{"codexHome":"%s"}}\n' "$CODEX_HOME" ;;
    *'"method":"account/rateLimits/read"'*)
      case "$CODEX_HOME" in
        *"/.codex") printf '{"id":2,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":10,"windowDurationMins":300},"secondary":{"usedPercent":20,"windowDurationMins":10080}}}}\n' ;;
        *"/.codex-account-b") printf '{"id":2,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":30,"windowDurationMins":300},"secondary":{"usedPercent":40,"windowDurationMins":10080}}}}\n' ;;
        *"/.codex-account-3") printf '{"id":2,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":50,"windowDurationMins":300},"secondary":{"usedPercent":60,"windowDurationMins":10080}}}}\n' ;;
      esac
      exit 0 ;;
  esac
done
`)
	if err := os.Chmod(filepath.Join(bin, "codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.run(ctx, []string{"add", "codex", "work_b", "--from", dirB}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := a.run(ctx, []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"CODEX  3 accounts", "work_b *", "Original CLI (unlinked)", "codex3 (unlinked)", "90.0%", "70.0%", "50.0%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "codex2 (unlinked)") {
		t.Fatalf("linked codex account duplicated as unlinked: %s", got)
	}
}

func TestUsageSkeletonAndProgressRenderers(t *testing.T) {
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	pending := usageProfilePendingRows("agy2", true, false)
	if !strings.Contains(pending, "agy2 *") || !strings.Contains(pending, "checking...") {
		t.Fatalf("unexpected pending rows: %q", pending)
	}
	agyTargets := []usageTarget{{Name: "agy2", Active: true}, {Name: "agy3"}}
	agyResults := []usageResult{
		{Done: true, Groups: []quotaGroup{{Name: "Gemini Models", Buckets: []quotaBucket{{Window: "5h", RemainingFraction: 0.9}}}}},
		{Done: false},
	}
	doc := renderUsageDocument(now, false, agyTargets, agyResults, nil, nil, nil, nil)
	if !strings.Contains(doc, "90.0%") || !strings.Contains(doc, "checking...") {
		t.Fatalf("renderUsageDocument missing mixed done/pending states: %s", doc)
	}
	prog := renderUsageProgress(now, false, agyTargets, agyResults, nil, nil, nil, nil)
	if !strings.Contains(prog, "ANTIGRAVITY  1/2") || !strings.Contains(prog, "90.0%") || !strings.Contains(prog, "checking...") {
		t.Fatalf("renderUsageProgress unexpected: %s", prog)
	}
	if strings.Contains(prog, "done") {
		t.Fatalf("renderUsageProgress should show real quota values instead of generic done: %s", prog)
	}
}

func TestUsageProbesAllAccountsInParallel(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
sleep 1
printf '%s\n' '`+sampleAgyUsage+`'
`)
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	for i, name := range []string{"acc1", "acc2", "acc3", "acc4"} {
		id := strings.Repeat(string(rune('a'+i)), 32)
		if err := a.s.Update(context.Background(), func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: name, ID: id})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.Root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")
	}
	start := time.Now()
	if err := a.run(context.Background(), []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if elapsed >= 2500*time.Millisecond {
		t.Fatalf("expected parallel probes (<2.5s), took %v", elapsed)
	}
	for _, name := range []string{"acc1", "acc2", "acc3", "acc4"} {
		if !strings.Contains(out.String(), name) {
			t.Fatalf("missing %s in parallel output: %s", name, out.String())
		}
	}
}

func TestUsageJSONOutputsStructuredQuotasWithoutANSI(t *testing.T) {
	a, out := testApp(t)
	bin := t.TempDir()
	put(t, filepath.Join(bin, "agy"), `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$2" != usage ] || [ "$3" != --json ]; then exit 44; fi
printf '%s\n' '`+sampleAgyUsage+`'
`)
	if err := os.Chmod(filepath.Join(bin, "agy"), 0700); err != nil {
		t.Fatal(err)
	}
	a.env = []string{"HOME=" + a.home, "PATH=" + bin + ":/bin:/usr/bin"}
	id := strings.Repeat("a", 32)
	if err := a.s.Update(context.Background(), func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: "google01", ID: id})
		st.Active["agy"] = "google01"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(a.s.Root, "profiles", id)
	if err := privateDir(root); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")

	if err := a.run(context.Background(), []string{"usage", "--json"}); err != nil {
		t.Fatal(err)
	}
	raw := out.String()
	if strings.Contains(raw, "\x1b[") {
		t.Fatalf("usage --json emitted ANSI escapes: %q", raw)
	}
	var doc struct {
		UpdatedAt            string   `json:"updatedAt"`
		UnsupportedProviders []string `json:"unsupportedProviders"`
		Accounts             []struct {
			Provider string `json:"provider"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
			Active   bool   `json:"active"`
			Groups   []any  `json:"groups"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("invalid usage json %q: %v", raw, err)
	}
	if doc.UpdatedAt == "" || len(doc.Accounts) != 1 || doc.Accounts[0].Name != "google01" || !doc.Accounts[0].Active || len(doc.Accounts[0].Groups) != 2 {
		t.Fatalf("unexpected usage json: %+v", doc)
	}
}

func TestClaudeStatusLineHookAndUsageReport(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()

	id := strings.Repeat("c", 32)
	if err := a.s.Update(ctx, func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "claude", Name: "work", ID: id})
		st.Active["claude"] = "work"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(a.s.Root, "profiles", id)
	if err := privateDir(root); err != nil {
		t.Fatal(err)
	}

	// Simulate Claude Code statusLine stdin update for this managed profile.
	a.env = []string{
		"HOME=" + a.home,
		"AIS_HOME=" + a.s.Root,
		"CLAUDE_CONFIG_DIR=" + root,
		"PATH=/bin:/usr/bin",
	}
	resetAt := time.Now().UTC().Add(3 * time.Hour).Unix()
	a.in = strings.NewReader(`{"rate_limits":{"five_hour":{"used_percentage":25,"resets_at":` + int64String(resetAt) + `},"seven_day":{"used_percentage":40,"resets_at":` + int64String(resetAt+36000) + `}}}`)
	if err := a.run(ctx, []string{"__claude-statusline"}); err != nil {
		t.Fatalf("__claude-statusline failed: %v", err)
	}
	a.env = []string{"HOME=" + a.home, "AIS_HOME=" + a.s.Root, "PATH=/bin:/usr/bin"}

	out.Reset()
	if err := a.run(ctx, []string{"usage", "--json"}); err != nil {
		t.Fatalf("usage --json failed: %v", err)
	}
	var doc struct {
		UnsupportedProviders []string `json:"unsupportedProviders"`
		Accounts             []struct {
			Provider string `json:"provider"`
			Name     string `json:"name"`
			Groups   []struct {
				Name    string `json:"name"`
				Buckets []struct {
					Window            string  `json:"window"`
					RemainingFraction float64 `json:"remainingFraction"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("decode usage json: %v (%s)", err, out.String())
	}
	for _, u := range doc.UnsupportedProviders {
		if u == "claude" {
			t.Fatalf("did not expect claude in unsupportedProviders when account is present: %+v", doc.UnsupportedProviders)
		}
	}
	if len(doc.Accounts) != 1 || doc.Accounts[0].Provider != "claude" || doc.Accounts[0].Name != "work" {
		t.Fatalf("unexpected accounts: %+v", doc.Accounts)
	}
	if len(doc.Accounts[0].Groups) != 1 || len(doc.Accounts[0].Groups[0].Buckets) != 2 || doc.Accounts[0].Groups[0].Buckets[0].RemainingFraction != 0.75 {
		t.Fatalf("unexpected claude quota buckets: %+v", doc.Accounts[0].Groups)
	}

	out.Reset()
	if err := a.run(ctx, []string{"usage"}); err != nil {
		t.Fatalf("usage failed: %v", err)
	}
	txt := out.String()
	if !strings.Contains(txt, "CLAUDE CODE") || !strings.Contains(txt, "work *") || !strings.Contains(txt, "75.0%") {
		t.Fatalf("expected CLAUDE CODE section in usage output:\n%s", txt)
	}
}

func int64String(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
