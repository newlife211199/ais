package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileMetaStoreCRUDRenameDeleteAndSanitize(t *testing.T) {
	s := testCoreStore(t)
	ctx := context.Background()

	meta, err := s.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if meta.Version != 1 || len(meta.Entries) != 0 {
		t.Fatalf("unexpected empty profile meta: %#v", meta)
	}

	if err := s.SetProfileMeta(ctx, "codex", "work", "Max\n20x", "Company\taccount\x00note"); err != nil {
		t.Fatal(err)
	}
	meta, err = s.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	got := meta.Entries[ProfileMetaKey("codex", "work")]
	if got.Tag != "Max 20x" || got.Note != "Company account note" {
		t.Fatalf("unexpected sanitized meta: %#v", got)
	}

	if err := s.RenameProfileMeta(ctx, "codex", "work", "office"); err != nil {
		t.Fatal(err)
	}
	meta, err = s.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := meta.Entries[ProfileMetaKey("codex", "work")]; ok {
		t.Fatal("old key remained after rename")
	}
	if meta.Entries[ProfileMetaKey("codex", "office")].Tag != "Max 20x" {
		t.Fatalf("renamed meta missing: %#v", meta.Entries)
	}

	if err := s.DeleteProfileMeta(ctx, "codex", "office"); err != nil {
		t.Fatal(err)
	}
	meta, err = s.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Entries) != 0 {
		t.Fatalf("expected empty entries after delete: %#v", meta.Entries)
	}

	// Clearing tag and note removes entry.
	if err := s.SetProfileMeta(ctx, "agy", "default", "Primary", "Keep"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProfileMeta(ctx, "agy", "default", "  ", ""); err != nil {
		t.Fatal(err)
	}
	meta, err = s.ReadProfileMeta()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Entries) != 0 {
		t.Fatalf("expected empty entries when clearing tag & note: %#v", meta.Entries)
	}

	// Reject oversized or public file.
	path := filepath.Join(s.Root, profileMetaFile)
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 10)), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadProfileMeta(); err == nil {
		t.Fatal("accepted public profile-meta.json")
	}
}
