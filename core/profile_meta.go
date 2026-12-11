package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	profileMetaFile     = "profile-meta.json"
	profileMetaLockFile = "profile-meta.lock"
	maxProfileMetaBytes = 512 << 10
	maxProfileTagRunes  = 20
	maxProfileNoteRunes = 120
)

// ProfileMeta holds user-defined non-secret tag and note metadata for an account.
type ProfileMeta struct {
	Tag  string `json:"tag,omitempty"`
	Note string `json:"note,omitempty"`
}

// ProfileMetaStore persists ProfileMeta entries independently of state.json v1.
type ProfileMetaStore struct {
	Version int                    `json:"version"`
	Entries map[string]ProfileMeta `json:"entries"`
}

func NewProfileMetaStore() ProfileMetaStore {
	return ProfileMetaStore{
		Version: 1,
		Entries: map[string]ProfileMeta{},
	}
}

func ProfileMetaKey(provider, name string) string {
	return provider + ":" + name
}

func cleanMetaText(raw string, maxRunes int) string {
	var b strings.Builder
	prevSpace := false
	runes := 0
	for _, r := range strings.TrimSpace(raw) {
		if r < 32 || r == 127 {
			if !prevSpace && b.Len() > 0 {
				if runes >= maxRunes {
					break
				}
				b.WriteByte(' ')
				runes++
				prevSpace = true
			}
			continue
		}
		if runes >= maxRunes {
			break
		}
		b.WriteRune(r)
		runes++
		prevSpace = r == ' '
	}
	return strings.TrimSpace(b.String())
}

func (s *Store) ReadProfileMeta() (ProfileMetaStore, error) {
	path := filepath.Join(s.Root, profileMetaFile)
	if err := PrivatePath(path, false); err != nil {
		if os.IsNotExist(err) {
			return NewProfileMetaStore(), nil
		}
		return NewProfileMetaStore(), err
	}
	info, err := os.Stat(path)
	if err != nil {
		return NewProfileMetaStore(), err
	}
	if info.Size() > maxProfileMetaBytes {
		return NewProfileMetaStore(), errors.New("profile-meta.json exceeds 512 KiB limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return NewProfileMetaStore(), err
	}
	defer func() { _ = f.Close() }()
	var store ProfileMetaStore
	dec := json.NewDecoder(io.LimitReader(f, maxProfileMetaBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&store); err != nil {
		return NewProfileMetaStore(), errors.New("invalid profile-meta.json")
	}
	if store.Version != 1 {
		return NewProfileMetaStore(), errors.New("unsupported profile-meta version")
	}
	if store.Entries == nil {
		store.Entries = map[string]ProfileMeta{}
	}
	return store, nil
}

func (s *Store) updateProfileMeta(ctx context.Context, fn func(*ProfileMetaStore) error) error {
	ctx, cancel := LockContext(ctx)
	defer cancel()
	release, err := TakeLock(ctx, filepath.Join(s.Root, profileMetaLockFile))
	if err != nil {
		return err
	}
	defer release()

	meta, err := s.ReadProfileMeta()
	if err != nil {
		if os.IsNotExist(err) {
			meta = NewProfileMetaStore()
		} else {
			return err
		}
	}
	if err := fn(&meta); err != nil {
		return err
	}
	meta.Version = 1
	if meta.Entries == nil {
		meta.Entries = map[string]ProfileMeta{}
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(s.Root, profileMetaFile), append(b, '\n'))
}

func (s *Store) SetProfileMeta(ctx context.Context, provider, name, tag, note string) error {
	if !KnownProvider(provider) {
		return errors.New("unknown provider")
	}
	if name != "default" && !ValidName(name) {
		return errors.New("invalid profile name")
	}
	cleanTag := cleanMetaText(tag, maxProfileTagRunes)
	cleanNote := cleanMetaText(note, maxProfileNoteRunes)
	return s.updateProfileMeta(ctx, func(m *ProfileMetaStore) error {
		key := ProfileMetaKey(provider, name)
		if cleanTag == "" && cleanNote == "" {
			delete(m.Entries, key)
			return nil
		}
		m.Entries[key] = ProfileMeta{Tag: cleanTag, Note: cleanNote}
		return nil
	})
}

func (s *Store) RenameProfileMeta(ctx context.Context, provider, oldName, newName string) error {
	return s.updateProfileMeta(ctx, func(m *ProfileMetaStore) error {
		oldKey := ProfileMetaKey(provider, oldName)
		newKey := ProfileMetaKey(provider, newName)
		if entry, ok := m.Entries[oldKey]; ok {
			m.Entries[newKey] = entry
			delete(m.Entries, oldKey)
		}
		return nil
	})
}

func (s *Store) DeleteProfileMeta(ctx context.Context, provider, name string) error {
	return s.updateProfileMeta(ctx, func(m *ProfileMetaStore) error {
		delete(m.Entries, ProfileMetaKey(provider, name))
		return nil
	})
}
