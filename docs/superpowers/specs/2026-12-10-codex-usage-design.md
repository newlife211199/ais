# Codex Usage Design — 2026-12-10

## Goal

Add native quota reading for Codex accounts in `ais usage` via the official `codex app-server --stdio` JSON-RPC protocol (`account/rateLimits/read`), covering all registered Codex profiles in AIS as well as the default `~/.codex` account when no Codex profiles are registered.

## Scope & Display Rules

In `ais usage`:

1. **Target accounts:**
   - Collect registered `codex` profiles from `state.json` (sorted by name).
   - If one or more `codex` profiles are registered, probe each profile using its isolated profile directory (`a.s.profileRoot(profile)`). Mark `* active` when `st.Active["codex"] == profile.Name`.
   - If zero `codex` profiles are registered, check whether the default Codex root (`a.sourceRoot(codexAdapter)`, honoring `CODEX_HOME` or `~/.codex`) exists as a non-symlink directory. If it exists, probe that single default root labeled `"Original CLI"` and mark it active (`active = true`).
   - If zero `codex` profiles are registered and the default Codex root does not exist, omit the `CODEX` section and keep the `CODEX        unavailable` line in `OTHER PROVIDERS` so output stays compact when Codex is not configured.

2. **Section formatting:**
   - Header: `CODEX  <N> accounts  * active` (or `1 account` / `N accounts` matching `ANTIGRAVITY`'s `N accounts` style) in cyan (`1;36`).
   - Columns: `  ACCOUNT / MODEL   5H LEFT / RESET            WEEK LEFT / RESET`.
   - Reuse `usageProfileRows` and `usageSeparator` for identical progress bars, percentages, color thresholds, and reset-time formatting.
   - When the `CODEX` section is rendered, omit `CODEX` from `OTHER PROVIDERS` (leaving `CLAUDE CODE` and `OTHER AI`).
   - Update footer note to `  — = reset time not reported · quotas are provider-specific`.

## Native Protocol (`codex app-server --stdio`)

For each Codex account root:

1. Validate native binary availability (`findNative("codex", envValue(a.env, "PATH"), self)`).
2. Construct isolated environment via `adapter.environment(a.env, root)`, which sets `CODEX_HOME=<root>` and rejects conflicting auth env vars (`OPENAI_API_KEY`, `CODEX_API_KEY`, etc.). Note: `codex` may store credentials in `auth.json` or its scoped OS Keychain, so AIS does not require `auth.json` on disk.
3. Run `exec.CommandContext(ctx, native, "app-server", "--stdio")` under a 20-second timeout with `Stderr = io.Discard` (never surface raw native stderr/credentials).
4. Perform newline-delimited JSON-RPC over stdin/stdout:
   - Write `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"ais","version":Version}}}`.
   - Read stdout lines (bounded per-line and total bytes up to 1 MiB) until an object with `id == 1` arrives (ignoring async server notifications). Fail if an RPC `error` is returned or EOF/timeout occurs.
   - Write `{"jsonrpc":"2.0","method":"initialized"}` and `{"jsonrpc":"2.0","id":2,"method":"account/rateLimits/read","params":{}}`.
   - Read stdout lines until an object with `id == 2` arrives. Fail if an RPC `error` is returned (e.g., signed-out account).
   - Close stdin and wait for process exit.

## Payload Parsing (`parseCodexUsage`)

Parse `GetAccountRateLimitsResponse` JSON (`result` payload):

- Prefer `rateLimitsByLimitId` when non-empty (ordered with `"codex"` first, remaining limit IDs sorted alphabetically). Otherwise fall back to `rateLimits`.
- Group label: `limitName` if non-empty, else `"Codex"` when `limitId == "codex"` (or empty), else `limitId`, sanitized with `cleanQuotaLabel`.
- Window mapping for `primary` and `secondary`:
  - Reject missing/out-of-range `usedPercent` (`< 0` or `> 100`).
  - `RemainingFraction = float64(100 - usedPercent) / 100.0`.
  - Window name: if `windowDurationMins != nil`, classify `<= 360` as `"5h"` and `>= 1440` as `"weekly"` (ignore unrecognized durations if both standard slots are otherwise filled, or map remaining slot cleanly); if `windowDurationMins == nil`, map `primary` -> `"5h"` and `secondary` -> `"weekly"`.
  - `ResetTime`: if `resetsAt != nil && *resetsAt > 0`, `time.Unix(*resetsAt, 0)`.
- Require at least one parsed `quotaGroup` with at least one `quotaBucket`; otherwise return an error so the account displays `unavailable  ·  run ais doctor` and `ais usage` exits non-zero.

## Testing Strategy

- Unit tests in `internal/ais/usage_test.go`:
  - `parseCodexUsage`: multi-bucket `rateLimitsByLimitId`, single-bucket `rateLimits`, percentage conversion, `resetsAt` timestamps, rejection of invalid/out-of-range/error payloads.
  - `ais usage` with fake `codex` binary implementing `app-server --stdio`:
    - Registered Codex profiles (`work`, `personal`): verifies per-profile `CODEX_HOME`, active marker `*`, progress bars, reset times, and unchanged `state.json`.
    - Fallback `Original CLI` when no Codex profile is registered and `~/.codex` exists.
    - Error / signed-out handling without exposing `stderr` secrets.
- E2E test in `tests/e2e.py`:
  - Add `app-server --stdio` support to the `codex` fixture and verify `ais usage` displays Codex quotas alongside Antigravity without modifying `state.json`.
