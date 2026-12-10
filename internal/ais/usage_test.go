package ais

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		if err := a.s.update(context.Background(), func(st *state) error {
			st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: name, ID: id})
			if i == 0 {
				st.Active["agy"] = name
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(a.s.root, "profiles", id)
		if err := privateDir(root); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")
	}
	before, err := os.ReadFile(filepath.Join(a.s.root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"usage"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"google01", "google02", "active", "Gemini Models", "47.5%", "2026-12-13", "CODEX", "CLAUDE CODE", "unavailable"} {
		if !strings.Contains(got, want) {
			t.Fatalf("usage missing %q: %s", want, got)
		}
	}
	if !strings.Contains(got, "Gemini Models: weekly 47.5%") || strings.Count(got, "\n") > 21 {
		t.Fatal("usage overview is too tall for a small terminal")
	}
	after, err := os.ReadFile(filepath.Join(a.s.root, "state.json"))
	if err != nil || string(after) != string(before) {
		t.Fatal("usage changed AIS selection")
	}
	if err := a.run(context.Background(), []string{"usage", "extra"}); err == nil {
		t.Fatal("usage accepted extra arguments")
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
	if err := a.s.update(context.Background(), func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "agy", Name: "google01", ID: id})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(a.s.root, "profiles", id)
	if err := privateDir(root); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "antigravity-oauth-token"), "fixture")
	err := a.run(context.Background(), []string{"usage"})
	if err == nil || strings.Contains(out.String()+err.Error(), "SECRET-CREDENTIAL") {
		t.Fatalf("unsafe native failure: %v %s", err, out.String())
	}
}
