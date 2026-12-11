package core

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestListAndPruneRetainedRoots(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()
	profilesDir := filepath.Join(s.Root, "profiles")
	if err := PrivateDir(profilesDir); err != nil {
		t.Fatal(err)
	}

	activeID := strings.Repeat("a", 32)
	retainedManagedID := strings.Repeat("b", 32)
	retainedLinkedID := strings.Repeat("c", 32)
	symlinkID := strings.Repeat("d", 32)

	if err := s.Update(ctx, func(st *State) error {
		st.Profiles = append(st.Profiles, Profile{Provider: "codex", Name: "work", ID: activeID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	activeDir := filepath.Join(profilesDir, activeID)
	if err := PrivateDir(activeDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(activeDir, "auth.json"), []byte("ACTIVE"), 0600); err != nil {
		t.Fatal(err)
	}

	managedDir := filepath.Join(profilesDir, retainedManagedID)
	if err := PrivateDir(managedDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managedDir, ".ais-profile.json"), []byte(`{"provider":"codex","name":"old","id":"`+retainedManagedID+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managedDir, "auth.json"), []byte("1234567890"), 0600); err != nil {
		t.Fatal(err)
	}

	extDir := filepath.Join(t.TempDir(), "external-codex")
	if err := PrivateDir(extDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "auth.json"), []byte("EXTERNAL-KEEP"), 0600); err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(profilesDir, retainedLinkedID)
	if err := PrivateDir(linkedDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linkedDir, ".ais-profile.json"), []byte(`{"provider":"codex","name":"ext","id":"`+retainedLinkedID+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteCodexLink(linkedDir, extDir, s.Root); err != nil {
		t.Fatal(err)
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(profilesDir, symlinkID)); err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	logoutMarker := filepath.Join(t.TempDir(), "logout-count")
	codexScript := "#!/bin/sh\nif [ \"$1\" = logout ]; then echo \"$CODEX_HOME\" >> " + logoutMarker + "; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(codexScript), 0700); err != nil {
		t.Fatal(err)
	}

	svc := NewService(s, filepath.Dir(s.Root), []string{"HOME=" + filepath.Dir(s.Root), "PATH=" + bin + ":/bin:/usr/bin"}, "", nil)

	dry, err := svc.PruneRetainedRoots(ctx, GCOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.TotalCount != 3 || dry.DeletedCount != 0 || dry.TotalBytes <= 0 {
		t.Fatalf("unexpected dry run report: %#v", dry)
	}

	rep, err := svc.PruneRetainedRoots(ctx, GCOptions{DryRun: false, Logout: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.DeletedCount != 2 || len(rep.Errors) != 1 {
		t.Fatalf("expected 2 deletions and 1 symlink error, got %#v", rep)
	}
	if _, err := os.Stat(activeDir); err != nil {
		t.Fatalf("active profile directory was removed: %v", err)
	}
	if _, err := os.Stat(managedDir); !os.IsNotExist(err) {
		t.Fatalf("managed retained root still exists: %v", err)
	}
	if _, err := os.Stat(linkedDir); !os.IsNotExist(err) {
		t.Fatalf("linked wrapper root still exists: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(extDir, "auth.json")); err != nil || string(b) != "EXTERNAL-KEEP" {
		t.Fatalf("external linked directory modified: %v %q", err, string(b))
	}
	if _, err := os.Lstat(filepath.Join(profilesDir, symlinkID)); err != nil {
		t.Fatalf("symlink entry should remain untouched: %v", err)
	}
	loggedOut, err := os.ReadFile(logoutMarker)
	if err != nil {
		t.Fatalf("expected native logout for managed root: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(loggedOut)), "\n")
	if len(lines) != 1 || lines[0] != managedDir {
		t.Fatalf("expected logout only for managedDir, got %q", string(loggedOut))
	}
}

func TestPruneRetainedRootsKeepsDirWhenLogoutFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture test")
	}
	s := testCoreStore(t)
	ctx := context.Background()
	profilesDir := filepath.Join(s.Root, "profiles")
	if err := PrivateDir(profilesDir); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("e", 32)
	dir := filepath.Join(profilesDir, id)
	if err := PrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".ais-profile.json"), []byte(`{"provider":"codex","name":"broken","id":"`+id+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	svc := NewService(s, filepath.Dir(s.Root), []string{"HOME=" + filepath.Dir(s.Root), "PATH=" + bin + ":/bin:/usr/bin"}, "", nil)
	rep, err := svc.PruneRetainedRoots(ctx, GCOptions{DryRun: false, Logout: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.DeletedCount != 0 || len(rep.Errors) != 1 {
		t.Fatalf("expected 0 deletions and 1 error, got %#v", rep)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("root should be preserved when logout fails: %v", err)
	}
}
