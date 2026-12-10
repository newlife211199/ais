# Content-Based Account Discovery & Linking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Automatically discover Codex and Antigravity accounts by directory structure, shell config, and credentials (without name regexes), allow linking them into AIS under arbitrary names without copying tokens, and display all registered + unlinked accounts in `ais usage` and `ais doctor`.

**Architecture:** Add content-based `discoverAccounts` in `internal/ais/discovery.go`, add `codexDataRoot`/`writeCodexLink` in `internal/ais/codex_link.go` alongside relaxed single-segment validation in `internal/ais/agy_link.go`, wire `--from <dir>` and interactive link selection into `internal/ais/app.go`/`main.go`/`doctor.go`, and merge unlinked discovered accounts into `internal/ais/usage.go` deduplicated by canonical path.

**Tech Stack:** Go standard library only, `go test -race`, `go vet`, `.tools/golangci-lint`, `tests/e2e.py`.

## Global Constraints

- Go standard library only; never execute or `eval` user shell rc files or scripts during discovery.
- Never copy or print native credentials (`auth.json`, `antigravity-oauth-token`).
- Keep `state.json` immutable during `ais ls`, `ais doctor`, and `ais usage`.
- Preserve backward compatibility for `ais add agy agy2` and all existing unit/E2E tests.

---

### Task 1: Content-based discovery (`discoverAccounts`) and `ais doctor` reporting

**Files:**
- Modify: `internal/ais/discovery.go`
- Test: `internal/ais/discovery_test.go`

**Interfaces:**
- Produces: `discoveredAccount` struct, `discoverAccounts(home, pathEnv, self string) []discoveredAccount`, `normalizeSuggestedName(raw string) string`, `canonicalDir(path string) string` in `internal/ais/discovery.go`.

- [ ] **Step 1: Write failing tests in `internal/ais/discovery_test.go`**

Test arbitrary `~/.codex-account-b`, `alias codex2='CODEX_HOME="$HOME/.codex-account-b" codex'` in `~/.zshrc`, wrapper script with `CODEX_HOME=...`, arbitrary `~/.gemini/custom-agy` and `agy-work` wrapper, and deduplication by canonical path.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -race ./internal/ais -run TestDiscoverAccounts`
Expected: FAIL (`undefined: discoverAccounts`).

- [ ] **Step 3: Implement `discoverAccounts` in `internal/ais/discovery.go`**

Implement static shell rc/wrapper parsing, `$HOME/.codex*` and `~/.gemini/*` scanning, credential verification, canonical deduplication, and suggested-name normalization.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race -v ./internal/ais -run TestDiscoverAccounts`
Expected: PASS

- [ ] **Step 5: Commit Task 1**

```bash
git add internal/ais/discovery.go internal/ais/discovery_test.go
git commit -m "feat: add content-based Codex and Antigravity account discovery"
```

---

### Task 2: Generalize linking for Codex (`.ais-codex-link.json`) and arbitrary Antigravity roots (`--from`)

**Files:**
- Create: `internal/ais/codex_link.go`
- Modify: `internal/ais/agy_link.go`
- Modify: `internal/ais/app.go`
- Modify: `internal/ais/main.go`
- Modify: `internal/ais/doctor.go`
- Modify: `internal/ais/discovery.go` (`printInstalled`)
- Test: `internal/ais/app_test.go`, `internal/ais/discovery_test.go`

**Interfaces:**
- Produces: `writeCodexLink(root, target string) error`, `codexDataRoot(root, aisRoot string) (string, bool, error)` in `internal/ais/codex_link.go`; updated `writeAgyLink` / `agyDataRoot` accepting any clean `~/.gemini/<dir>`; `ais add <provider> <name> --from <dir>` and interactive link choice in `internal/ais/app.go`.

- [ ] **Step 1: Write failing tests in `internal/ais/app_test.go` and `internal/ais/discovery_test.go`**

Test linking `~/.codex-account-b` as `work2` via `ais add codex work2 --from <dir>`, linking `~/.gemini/custom-agy` as `my_agy` via `ais add agy my_agy --from <dir>`, interactive `ais add` picking a discovered Codex account, `doctor` showing linked status without suggesting re-add, and `ais rm` keeping external credentials intact.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -race ./internal/ais -run 'TestLinkExternal|TestAddInteractiveLink'`
Expected: FAIL

- [ ] **Step 3: Implement `codex_link.go`, update `agy_link.go`, `app.go`, `main.go`, `doctor.go`, and `discovery.go`**

Wire `codexDataRoot` across launch, doctor, add, and discovery; relax `agy_link.go` directory name validation; add `--from` and interactive link prompt in `app.go`; update `help` and `README.md`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race -v ./internal/ais -run 'TestLinkExternal|TestAddInteractiveLink|TestDiscoverAccounts|TestRenamedLinked'`
Expected: PASS

- [ ] **Step 5: Commit Task 2**

```bash
git add internal/ais/codex_link.go internal/ais/agy_link.go internal/ais/app.go internal/ais/main.go internal/ais/doctor.go internal/ais/discovery.go internal/ais/app_test.go internal/ais/discovery_test.go README.md
git commit -m "feat: allow linking discovered Codex and Antigravity accounts under any name"
```

---

### Task 3: Merge unlinked discovered accounts into `ais usage` and verify full suite

**Files:**
- Modify: `internal/ais/usage.go`
- Test: `internal/ais/usage_test.go`
- Test: `tests/e2e.py`

**Interfaces:**
- Consumes: `discoverAccounts` from `internal/ais/discovery.go`, `codexDataRoot` from `internal/ais/codex_link.go`, `agyDataRoot` from `internal/ais/agy_link.go`.

- [ ] **Step 1: Write failing tests in `internal/ais/usage_test.go` and `tests/e2e.py`**

Test that `ais usage` lists registered Codex profiles plus unlinked discovered `~/.codex-account-b` / `~/.codex-account-3` without duplicating linked roots or changing `state.json`.

- [ ] **Step 2: Run unit tests to verify they fail**

Run: `go test -race ./internal/ais -run TestUsageIncludesUnlinkedDiscovered`
Expected: FAIL

- [ ] **Step 3: Update `codexUsageTargets` and `agyUsageTargets` in `internal/ais/usage.go`**

Resolve registered profile roots (`codexDataRoot` / `agyDataRoot`), track canonical paths, append unlinked discovered accounts (`Original CLI` for `~/.codex` when `st.Active["codex"] == ""`, else `<SuggestedName> (unlinked)`).

- [ ] **Step 4: Run full verification suite and reinstall**

Run: `make test && make vet && make lint`
Expected: All Go unit tests, 23+ Python E2E tests, probe tests, `go vet`, and `golangci-lint` pass with 0 issues.

- [ ] **Step 5: Commit Task 3 and reinstall `./dist/ais`**

```bash
git add internal/ais/usage.go internal/ais/usage_test.go tests/e2e.py
git commit -m "feat: include unlinked discovered accounts in ais usage"
```
