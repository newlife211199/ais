package ais

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testStore(t *testing.T) *store {
	t.Helper()
	s, err := openStore(filepath.Join(t.TempDir(), "ais"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNames(t *testing.T) {
	for _, name := range []string{"work", "max01", "google-01", "work_local"} {
		if !validName(name) {
			t.Errorf("rejected %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "../x", "a/b", "a\\b", "-bad", "a b", "x\n", "default", "A"} {
		if validName(name) {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestStoreRoundTripAndCorruption(t *testing.T) {
	s := testStore(t)
	if err := s.update(context.Background(), func(st *state) error {
		st.Profiles = append(st.Profiles, profile{Provider: "codex", Name: "work", ID: "0123456789abcdef0123456789abcdef"})
		st.Active["codex"] = "work"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st, err := s.read()
	if err != nil || st.Active["codex"] != "work" {
		t.Fatalf("round trip: %v %v", st, err)
	}
	for _, bad := range []string{`{`, `{"version":2}`, `{"version":1,"surprise":true}`, `{"version":1} {}`, `{"version":1,"active":{"codex":"missing"}}`, `{"version":1,"profiles":[{"provider":"codex","name":"x","id":"../../outside"}]}`} {
		if err := os.WriteFile(filepath.Join(s.root, "state.json"), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.read(); err == nil {
			t.Errorf("accepted corrupt state %s", bad)
		}
	}
}

func TestConcurrentUpdatesAndRollback(t *testing.T) {
	s := testStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := s.update(context.Background(), func(st *state) error {
				st.Profiles = append(st.Profiles, profile{Provider: "codex", Name: fmt.Sprintf("p%d", i), ID: fmt.Sprintf("%032x", i)})
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	st, err := s.read()
	if err != nil || len(st.Profiles) != 20 {
		t.Fatalf("lost update %v %v", st, err)
	}
	err = s.update(context.Background(), func(st *state) error { st.Profiles = nil; return fmt.Errorf("abort") })
	if err == nil {
		t.Fatal("missing error")
	}
	st, err = s.read()
	if err != nil || len(st.Profiles) != 20 {
		t.Fatal("rollback failed")
	}
}

func TestStoreRejectsSymlinkAndPublicFiles(t *testing.T) {
	s := testStore(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.root, "state.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.read(); err == nil {
		t.Fatal("followed symlink")
	}
	if err := os.Remove(filepath.Join(s.root, "state.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.root, "state.json"), []byte(`{"version":1}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.read(); err == nil {
		t.Fatal("accepted readable state")
	}
}

func TestLockCancellation(t *testing.T) {
	s := testStore(t)
	release, err := takeLock(context.Background(), filepath.Join(s.root, "state.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := takeLock(ctx, filepath.Join(s.root, "state.lock")); err == nil {
		t.Fatal("lock did not cancel")
	}
}

func TestMissingVersionIsNotFreshState(t *testing.T) {
	s := testStore(t)
	for _, body := range []string{`{}`, `null`, `{"profiles":[],"active":{}}`} {
		if err := os.WriteFile(filepath.Join(s.root, "state.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.read(); err == nil {
			t.Errorf("accepted missing version: %s", body)
		}
	}
}

func TestOversizedStateRejected(t *testing.T) {
	s := testStore(t)
	body := append([]byte(`{"version":1,"profiles":[],"active":{}}`), make([]byte, 1<<20)...)
	for i := len(body) - (1 << 20); i < len(body); i++ {
		body[i] = ' '
	}
	if err := os.WriteFile(filepath.Join(s.root, "state.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.read(); err == nil {
		t.Fatal("oversized JSON accepted")
	}
}

func FuzzRegistryValidation(f *testing.F) {
	for _, seed := range []string{`{"version":1,"profiles":[],"active":{}}`, `{}`, `null`, `{"version":1,"profiles":[{"provider":"codex","name":"../escape","id":"../../x"}]}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		var st state
		if json.Unmarshal([]byte(body), &st) != nil {
			return
		}
		if st.validate() != nil {
			return
		}
		for _, p := range st.Profiles {
			if !validName(p.Name) || !validID(p.ID) || !knownProvider(p.Provider) {
				t.Fatal("unsafe accepted profile")
			}
		}
		for provider, name := range st.Active {
			if _, ok := st.find(provider, name); !ok {
				t.Fatal("dangling selection")
			}
		}
	})
}

func TestInheritedRootValidatesOwnershipAndProvider(t *testing.T) {
	a, _ := testApp(t)
	if err := a.run(context.Background(), []string{"add", "codex", "work"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := st.find("codex", "work")
	root, err := a.s.profileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.s.inheritedRoot("codex", root); err != nil || got != root {
		t.Fatalf("valid root: %s %v", got, err)
	}
	if _, err := a.s.inheritedRoot("claude", root); err == nil {
		t.Fatal("cross-provider root accepted")
	}
	if got, err := a.s.inheritedRoot("codex", t.TempDir()); err != nil || got != "" {
		t.Fatal("external root treated as managed")
	}
	if got, err := a.s.inheritedRoot("codex", ""); err != nil || got != "" {
		t.Fatal("empty root treated as managed")
	}
	put(t, filepath.Join(root, ".ais-profile.json"), `{}`)
	if _, err := a.s.inheritedRoot("codex", root); err == nil {
		t.Fatal("invalid metadata accepted")
	}
}
