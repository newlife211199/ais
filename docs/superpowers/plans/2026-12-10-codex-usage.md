# Codex Usage Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Enable `ais usage` to read and display Codex quota (5h and weekly remaining percentages + reset times) via `codex app-server --stdio` for registered Codex profiles or the default `~/.codex` account when none are registered.

**Architecture:** Add `parseCodexUsage` and `codexUsage` in `internal/ais/usage.go` using newline-delimited JSON-RPC over stdin/stdout (`initialize` -> `initialized` -> `account/rateLimits/read`), reusing `quotaGroup`/`quotaBucket` and `usageProfileRows` from `usage_view.go`. Render a dedicated `CODEX` section in `ais usage` when registered Codex profiles or the default `~/.codex` directory exist, while preserving the compact `OTHER PROVIDERS` fallback when Codex is unconfigured.

**Tech Stack:** Go standard library (`bufio`, `encoding/json`, `os/exec`, `sort`, `time`), `go test -race`, `go vet`, `.tools/golangci-lint`, `tests/e2e.py`.

## Global Constraints

- Go standard library only; no external dependencies or AIS network client.
- Never read or print Codex credentials or raw native `stderr`.
- Reject conflicting Codex auth environment overrides via `adapter.environment`.
- Never mutate `state.json` during `ais usage`.
- Preserve existing `ANTIGRAVITY` tests and compact layout when Codex is unconfigured.

---

### Task 1: Add `parseCodexUsage` and `codexUsage` (`codex app-server --stdio` JSON-RPC client)

**Files:**
- Modify: `internal/ais/usage.go:1-136`
- Test: `internal/ais/usage_test.go`

**Interfaces:**
- Produces: `parseCodexUsage(body []byte) ([]quotaGroup, error)` and `(a *app) codexUsage(ctx context.Context, p adapter, native, root string) ([]quotaGroup, error)` in `internal/ais/usage.go`.

- [ ] **Step 1: Write failing unit tests for `parseCodexUsage` in `internal/ais/usage_test.go`**

Add tests for valid single-bucket/multi-bucket payloads, `usedPercent` -> `RemainingFraction` conversion, `resetsAt` Unix timestamp parsing, and rejection of invalid/out-of-range inputs.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -race ./internal/ais -run TestParseCodexUsage`
Expected: FAIL (`undefined: parseCodexUsage`).

- [ ] **Step 3: Implement `parseCodexUsage` and `codexUsage` in `internal/ais/usage.go`**

Implement `parseCodexSnapshot`, `parseCodexUsage`, and `codexUsage` (running `native app-server --stdio` with `CODEX_HOME=<root>`, `Stderr = io.Discard`, bounded stdout scanner/reader up to 1 MiB, `initialize` -> `initialized` -> `account/rateLimits/read`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race -v ./internal/ais -run TestParseCodexUsage`
Expected: PASS

- [ ] **Step 5: Commit Task 1**

```bash
git add internal/ais/usage.go internal/ais/usage_test.go
git commit -m "feat: add codex app-server usage parser and RPC probe"
```

---

### Task 2: Integrate `CODEX` section into `ais usage` and add unit + E2E tests

**Files:**
- Modify: `internal/ais/usage.go:136-216`
- Modify: `internal/ais/usage_view.go` (if needed for reusable section rendering)
- Test: `internal/ais/usage_test.go`
- Test: `tests/e2e.py`

**Interfaces:**
- Consumes: `codexUsage` from Task 1 and `usageProfileRows`/`usageSeparator` from `internal/ais/usage_view.go`.

- [ ] **Step 1: Write failing tests in `internal/ais/usage_test.go` and `tests/e2e.py`**

Add unit tests for:
- `TestUsageRunsNativeForEachCodexProfileWithoutChangingSelection`
- `TestUsageFallsBackToDefaultCodexWhenNoProfilesRegistered`
- `TestUsageCodexFailureDoesNotExposeNativeOutput`
And update `tests/e2e.py` fixture (`app-server --stdio`) + add `test_usage_reads_codex_profiles_and_default`.

- [ ] **Step 2: Run unit tests to verify they fail**

Run: `go test -race ./internal/ais -run TestUsage.*Codex`
Expected: FAIL (no `CODEX` quota rows rendered).

- [ ] **Step 3: Update `(a *app) usage` in `internal/ais/usage.go`**

Add Codex target collection (registered `codex` profiles, or `"Original CLI"` when `len(codexProfiles) == 0` and `a.sourceRoot(codexAdapter)` is an existing non-symlink directory), render `CODEX` section in cyan (`1;36`) using `usageProfileRows` and `usageSeparator`, and keep `CODEX` in `OTHER PROVIDERS` only when no Codex section was rendered.

- [ ] **Step 4: Run full verification suite**

Run: `make test && make vet && make lint`
Expected: All Go tests, E2E tests, probe tests, `go vet`, and `golangci-lint` pass with 0 errors.

- [ ] **Step 5: Commit Task 2**

```bash
git add internal/ais/usage.go internal/ais/usage_test.go tests/e2e.py
git commit -m "feat: display Codex quota in ais usage"
```
