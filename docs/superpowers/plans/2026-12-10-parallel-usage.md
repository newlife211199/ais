# Parallel Usage Probing & In-Place ANSI Updates Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make `ais usage` probe all Antigravity and Codex accounts concurrently and update an initial skeleton table in-place via ANSI on interactive TTYs.

**Architecture:** Add `terminalSize` in `terminal_unix.go` / `terminal_other.go`, add `usageProfilePendingRows`, `renderUsageDocument`, and `renderUsageProgress` in `internal/ais/usage_view.go`, and update `(a *app) usage` in `internal/ais/usage.go` to dispatch bounded parallel workers and drive in-place TTY redraws.

**Tech Stack:** Go standard library (`sync`, `syscall`, `unsafe`), `go test -race`, `go vet`, `.tools/golangci-lint`, `tests/e2e.py`.

---

### Task 1: Add terminal size helper and pending/document/progress renderers

**Files:**
- Modify: `internal/ais/terminal_unix.go`
- Modify: `internal/ais/terminal_other.go`
- Modify: `internal/ais/usage_view.go`
- Test: `internal/ais/usage_test.go`

- [ ] **Step 1: Write failing tests for pending skeleton & document rendering in `internal/ais/usage_test.go`**
- [ ] **Step 2: Run tests to verify failure**
- [ ] **Step 3: Implement `terminalSize` and `renderUsageDocument` / `renderUsageProgress`**
- [ ] **Step 4: Run tests to verify pass**
- [ ] **Step 5: Commit Task 1**

### Task 2: Parallelize `ais usage` probes and wire in-place TTY updates

**Files:**
- Modify: `internal/ais/usage.go`
- Test: `internal/ais/usage_test.go`

- [ ] **Step 1: Write failing concurrency timing test in `internal/ais/usage_test.go`**
- [ ] **Step 2: Run test to verify failure (sequential exceeds parallel deadline)**
- [ ] **Step 3: Implement bounded parallel probing + in-place TTY redraw in `internal/ais/usage.go`**
- [ ] **Step 4: Run `make test && make vet && make lint` and reinstall `./dist/ais`**
- [ ] **Step 5: Commit Task 2**
