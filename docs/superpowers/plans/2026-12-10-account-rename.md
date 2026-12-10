# Account Rename Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `ais rename [provider old new]` (with alias `ais mv`) so existing registered accounts can be renamed in both direct CLI and interactive modes without altering their profile ID, active sessions, or linked Antigravity roots.

**Architecture:** Update `profile.Name` (and `state.Active[provider]` if currently selected) inside `store.update` under `state.lock`, while atomically updating `.ais-profile.json` inside the profile's immutable directory. Update `discovery.go` (`printInstalled`) to recognize renamed linked `agyN` profiles via `.ais-agy-link.json` so `ais doctor` continues reporting those slots as registered.

**Tech Stack:** Go standard library only (`internal/ais`), `go test -race`, `go vet`, `.tools/golangci-lint`, Python E2E suite (`tests/e2e.py`).

## Global Constraints

- Go standard library only; no external dependencies.
- Profile names must satisfy `validName`: `^[a-z0-9][a-z0-9_-]{0,47}$` and not `"default"`.
- Immutable profile directory IDs (`profile.ID`) and credentials/links inside `~/.ais/profiles/<ID>/` must never be moved, copied, or deleted on rename.
- Registry and metadata writes must use `atomicWrite` with `0600` file permissions and `state.lock`.
- Both `ais rename [provider old new]` and `ais mv [provider old new]` must be supported (1 arg interactive or 4 args direct).

---

### Task 1: Add `ais rename` / `ais mv` command, validation, interactive flow, and state/metadata updates

**Files:**
- Modify: `internal/ais/app.go:18-91`
- Modify: `internal/ais/app.go:325-350`
- Test: `internal/ais/app_test.go`

**Interfaces:**
- Produces: `(a *app) renameCommand(ctx context.Context, args []string) error` and `(a *app) rename(ctx context.Context, provider, oldName, newName string) error` in `internal/ais/app.go`, dispatched from `(a *app) run(ctx context.Context, args []string) error` for `"rename"` and `"mv"`.

- [ ] **Step 1: Write the failing tests in `internal/ais/app_test.go`**

Append the following tests to `internal/ais/app_test.go`:

```go
func TestRenameDirectActiveAndInactiveProfilesAndMvAlias(t *testing.T) {
	a, out := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "codex", "personal"}, {"codex", "work"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	workBefore, _ := st.find("codex", "work")
	workRoot, err := a.s.profileRoot(workBefore)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(workRoot, "auth.json"), "KEEP-TOKEN")

	out.Reset()
	if err := a.run(ctx, []string{"rename", "codex", "work", "office"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Renamed codex / work to office.") {
		t.Fatalf("unexpected rename output: %q", out.String())
	}

	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("codex", "work"); ok {
		t.Fatal("old profile name still exists")
	}
	office, ok := st.find("codex", "office")
	if !ok || office.ID != workBefore.ID {
		t.Fatalf("renamed profile mismatch: %+v (want ID %s)", office, workBefore.ID)
	}
	if st.Active["codex"] != "office" {
		t.Fatalf("active profile = %q, want office", st.Active["codex"])
	}
	metaBytes, err := os.ReadFile(filepath.Join(workRoot, ".ais-profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta profile
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Name != "office" || meta.ID != workBefore.ID || meta.Provider != "codex" {
		t.Fatalf("unexpected .ais-profile.json metadata: %+v", meta)
	}
	if b, err := os.ReadFile(filepath.Join(workRoot, "auth.json")); err != nil || string(b) != "KEEP-TOKEN" {
		t.Fatal("credential file changed on rename")
	}
	root, err := a.s.inheritedRoot("codex", workRoot)
	if err != nil || root != workRoot {
		t.Fatalf("inheritedRoot failed after rename: %q, %v", root, err)
	}

	if err := a.run(ctx, []string{"mv", "codex", "personal", "home"}); err != nil {
		t.Fatal(err)
	}
	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("codex", "home"); !ok || st.Active["codex"] != "office" {
		t.Fatalf("mv failed or overwrote active profile: %+v, active=%q", st.Profiles, st.Active["codex"])
	}
}

func TestRenameInteractiveAndCancel(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	if err := a.run(ctx, []string{"add", "claude", "max01"}); err != nil {
		t.Fatal(err)
	}
	a.in = strings.NewReader("1\nwork_claude\n")
	if err := a.run(ctx, []string{"rename"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("claude", "work_claude"); !ok {
		t.Fatalf("interactive rename failed: %+v", st.Profiles)
	}

	a.reader = nil
	a.in = strings.NewReader("q\n")
	if err := a.run(ctx, []string{"mv"}); err != nil {
		t.Fatalf("q should cancel interactive mv without error: %v", err)
	}
	st, err = a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.find("claude", "work_claude"); !ok {
		t.Fatal("cancelled mv altered state")
	}
}

func TestRenameValidationErrors(t *testing.T) {
	a, _ := testApp(t)
	ctx := context.Background()
	for _, args := range [][]string{{"add", "codex", "work"}, {"add", "codex", "personal"}} {
		if err := a.run(ctx, args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"rename", "codex"},
		{"rename", "codex", "work"},
		{"mv", "codex", "work", "a", "b"},
		{"rename", "unknown", "work", "office"},
		{"rename", "codex", "work", "default"},
		{"rename", "codex", "default", "office"},
		{"rename", "codex", "work", "../bad"},
		{"rename", "codex", "../bad", "office"},
		{"rename", "codex", "work", "work"},
		{"rename", "codex", "missing", "office"},
		{"rename", "codex", "work", "personal"},
	} {
		if err := a.run(ctx, args); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
}
```

Ensure `"encoding/json"` is imported in `internal/ais/app_test.go`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -race ./internal/ais -run TestRename`
Expected: FAIL (`unknown command; run ais --help` or `json` undefined until import added).

- [ ] **Step 3: Implement `rename` / `mv` in `internal/ais/app.go`**

1. Update `help` in `internal/ais/app.go`:

```go
  ais rename [provider old new]  Rename an account (alias: mv)
```

2. Add `"rename", "mv"` case in `(a *app) run`:

```go
	case "rename", "mv":
		return a.renameCommand(ctx, args)
```

3. Implement `chooseExistingProfile`, `renameCommand`, and `rename` in `internal/ais/app.go` (reusing the existing profile picker logic from `accountCommand` so it is not duplicated):

```go
func (a *app) chooseExistingProfile(ctx context.Context) (string, string, bool, error) {
	st, err := a.s.read()
	if err != nil {
		return "", "", false, err
	}
	sortProfiles(st.Profiles)
	labels := make([]string, 0, len(st.Profiles))
	for _, p := range st.Profiles {
		labels = append(labels, p.Provider+" / "+p.Name)
	}
	n, err := a.choose(ctx, labels)
	if err != nil {
		if errors.Is(err, errMenuCancelled) {
			return "", "", true, nil
		}
		return "", "", false, err
	}
	return st.Profiles[n].Provider, st.Profiles[n].Name, false, nil
}
```

Update `accountCommand`'s `else` branch to call `chooseExistingProfile`, and add:

```go
func (a *app) renameCommand(ctx context.Context, args []string) error {
	if len(args) != 1 && len(args) != 4 {
		return fmt.Errorf("usage: ais %s [provider old new]", args[0])
	}
	var provider, oldName, newName string
	if len(args) == 4 {
		provider, oldName, newName = args[1], args[2], args[3]
	} else {
		var cancelled bool
		var err error
		provider, oldName, cancelled, err = a.chooseExistingProfile(ctx)
		if err != nil || cancelled {
			return err
		}
		newName, err = a.line("New profile name (lowercase letters, numbers, - or _): ")
		if err != nil {
			return err
		}
	}
	return a.rename(ctx, provider, oldName, newName)
}

func (a *app) rename(ctx context.Context, provider, oldName, newName string) error {
	if _, err := adapterFor(provider); err != nil {
		return err
	}
	if !validName(oldName) || !validName(newName) {
		return errors.New("invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved")
	}
	if oldName == newName {
		return errors.New("new profile name must differ from current name")
	}
	err := a.s.update(ctx, func(st *state) error {
		idx := -1
		for i, p := range st.Profiles {
			if p.Provider == provider && p.Name == oldName {
				idx = i
				break
			}
		}
		if idx < 0 {
			return errors.New("profile not found")
		}
		if _, exists := st.find(provider, newName); exists {
			return errors.New("profile already exists")
		}
		oldProfile := st.Profiles[idx]
		root, err := a.s.profileRoot(oldProfile)
		if err != nil {
			return err
		}
		updated := profile{Provider: provider, Name: newName, ID: oldProfile.ID}
		metadata, err := json.Marshal(updated)
		if err != nil {
			return err
		}
		if err := atomicWrite(filepath.Join(root, ".ais-profile.json"), metadata); err != nil {
			return err
		}
		st.Profiles[idx].Name = newName
		if st.Active[provider] == oldName {
			st.Active[provider] = newName
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.out, "Renamed %s / %s to %s.\n", provider, oldName, newName); err != nil {
		return err
	}
	return nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/ais -run TestRename`
Expected: PASS

- [ ] **Step 5: Commit Task 1**

```bash
git add internal/ais/app.go internal/ais/app_test.go
git commit -m "feat: add ais rename and mv account command"
```

---

### Task 2: Recognize renamed linked `agyN` slots in `discovery.go` and update docs

**Files:**
- Modify: `internal/ais/discovery.go:131-158`
- Test: `internal/ais/discovery_test.go`
- Modify: `README.md:53-100`

**Interfaces:**
- Consumes: `agyDataRoot(root, home string) (string, string, error)` from `internal/ais/agy_link.go` and `(s *store) profileRoot(p profile) (string, error)` from `internal/ais/store.go`.
- Produces: Updated `(a *app) printInstalled() error` recognizing both `profile.Name` and linked slot names `"agy" + strings.TrimPrefix(linkedDir, "antigravity-cli-")`.

- [ ] **Step 1: Write the failing test in `internal/ais/discovery_test.go`**

Append to `internal/ais/discovery_test.go`:

```go
func TestRenamedLinkedAgyStaysRegisteredInDoctorAndKeepsLink(t *testing.T) {
	a, out := testApp(t)
	home := a.home
	bin := t.TempDir()
	native := filepath.Join(bin, "agy")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.5.27; exit 0; fi
if [ "$1" = --app_data_dir=antigravity-cli-2 ] && [ "$2" = models ]; then exit 0; fi
exit 41
`
	put(t, native, script)
	if err := os.Chmod(native, 0700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(bin, "agy2")
	put(t, wrapper, "#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec "+native+" --app_data_dir=antigravity-cli-2 \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home, ".gemini", "antigravity-cli-2", "antigravity-oauth-token")
	put(t, token, "FIXTURE-ORIGINAL")
	a.env = []string{"HOME=" + home, "PATH=" + bin + ":/bin:/usr/bin"}
	if err := a.run(context.Background(), []string{"add", "agy", "agy2"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(context.Background(), []string{"rename", "agy", "agy2", "work"}); err != nil {
		t.Fatal(err)
	}
	st, err := a.s.read()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := st.find("agy", "work")
	if !ok {
		t.Fatal("renamed agy profile missing")
	}
	root, err := a.s.profileRoot(p)
	if err != nil {
		t.Fatal(err)
	}
	_, linkedDir, err := agyDataRoot(root, home)
	if err != nil || linkedDir != "antigravity-cli-2" {
		t.Fatalf("linked dir lost after rename: %q, %v", linkedDir, err)
	}
	out.Reset()
	if err := a.run(context.Background(), []string{"doctor"}); err != nil {
		t.Fatal(err)
	}
	doctorOut := out.String()
	if !strings.Contains(doctorOut, "agy2") || !strings.Contains(doctorOut, "[AIS profile registered]") {
		t.Fatalf("doctor did not recognize renamed linked agy2 slot: %s", doctorOut)
	}
	if strings.Contains(doctorOut, "ais add agy agy2") {
		t.Fatalf("doctor suggested re-adding already registered renamed slot: %s", doctorOut)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -race ./internal/ais -run TestRenamedLinkedAgyStaysRegisteredInDoctorAndKeepsLink`
Expected: FAIL (`doctor suggested re-adding already registered renamed slot`).

- [ ] **Step 3: Update `printInstalled` in `internal/ais/discovery.go` and document `rename` / `mv` in `README.md`**

In `internal/ais/discovery.go`:

```go
	registered := map[string]bool{}
	for _, profile := range st.Profiles {
		if profile.Provider != "agy" {
			continue
		}
		registered[profile.Name] = true
		if root, err := a.s.profileRoot(profile); err == nil {
			if _, linkedDir, err := agyDataRoot(root, a.home); err == nil && linkedDir != "" {
				registered["agy"+strings.TrimPrefix(linkedDir, "antigravity-cli-")] = true
			}
		}
	}
```

Note: on non-macOS systems where `agy` is unsupported, guard `TestRenamedLinkedAgyStaysRegisteredInDoctorAndKeepsLink` with `if runtime.GOOS != "darwin" { t.Skip("agy adapter requires macOS") }` if needed (check how `TestLinkedAgyUsesExistingRootWithoutCopyingToken` behaves in `discovery_test.go`). Let's check lines 120-137 of `discovery_test.go` during execution.

In `README.md`, add `ais rename` / `ais mv` to the usage block and non-interactive examples:

```sh
ais rename                # Đổi tên tài khoản đã có (`ais mv` cũng dùng được)
```
and
```markdown
Các dạng không tương tác: `ais login codex work`, `ais rename agy agy2 work`, `ais mv codex work office`, `ais rm claude max01`.
```

- [ ] **Step 4: Run tests and full verification suite**

Run:
- `go test -race -coverprofile=coverage.out ./...`
- `go vet ./...`
- `.tools/golangci-lint run ./...`
- `make test` (builds `dist/ais`, runs Go tests, `python3 tests/e2e.py`, `python3 tests/test_agy_probe.py`)
Expected: All checks and tests pass with exit code 0.

- [ ] **Step 5: Commit Task 2**

```bash
git add internal/ais/discovery.go internal/ais/discovery_test.go README.md
git commit -m "fix: recognize renamed linked agy slots in doctor and document rename"
```
