# AIS Desktop Security Review

## Security Controls Verified

1. **No Secrets in Frontend or IPC**:
   - `AccountDTO` and `UsageEntryDTO` contain only display labels, sanitized email strings (`CleanDisplayIdentity`), data directory paths, and quota fractions/reset timestamps.
   - `auth.json`, `.credentials.json`, `antigravity-oauth-token`, refresh tokens, and API keys are never returned by any Wails binding or stored in `localStorage`.
   - `StartAddOrLogin` captures native CLI `stdout`/`stderr` in memory buffers and discards raw native output; only high-level status or safe error messages are emitted via `ais:login-status`.
   - `RefreshAllUsage` and `RefreshAccountUsage` sanitize native CLI failures (`sanitizeUsageError`) before emitting to the UI.
2. **Minimal Wails Bindings & Input Validation**:
   - Internal lifecycle methods (`attachApp`, `shutdown`, `captureWindowBounds`, `checkExternalStateChange`) are unexported and excluded from Wails bindings (`15` bound methods total).
   - Every provider string is checked with `core.KnownProvider`; every profile name is checked with `core.ValidName` (`^[a-z0-9][a-z0-9_-]{0,47}$`, `default` reserved except in `SwitchAccount`); `--from` paths require absolute or `~/` prefix and undergo `SafeExternalDir` / `ValidateExternalCodexDir` / `ValidAgyAppDataDir` checks.
   - No arbitrary shell commands can be executed from the frontend; native CLIs are invoked with fixed `argv` arrays via `exec.CommandContext`.
3. **XSS & Injection Prevention**:
   - Frontend renders all dynamic strings (profile names, emails, paths, error messages, diagnostic lines) exclusively using `.textContent` / `document.createTextNode`, never `innerHTML`.
4. **Storage Integrity & Concurrency**:
   - `state.json`, `usage-cache.json`, and `desktop-settings.json` all enforce `0600` file permissions, `0700` directory permissions, symlink rejection (`PrivatePath`), size limits, strict `DisallowUnknownFields` JSON decoding, kernel file locks (`TakeLock`), and `AtomicWrite` (`CreateTemp` + `Sync` + `Rename` + `SyncDir`).
   - CLI and Desktop operate safely concurrently on the same `AIS_HOME`.
5. **Privacy & Network Boundaries**:
   - Zero telemetry, zero analytics, zero AIS-hosted servers, zero AIS user accounts.
   - Network traffic occurs only when native CLIs perform official OAuth or official quota queries (`agy usage --json`, `codex app-server --stdio`).
6. **Clean Teardown**:
   - Closing the window cancels any in-progress login or usage probe contexts, closes the `fsnotify` watcher, saves bounds if enabled, and terminates cleanly with zero lingering processes.
