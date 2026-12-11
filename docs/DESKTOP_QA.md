# AIS Desktop & CLI QA Test Report

## Executed Automated Suites

| Suite | Command | Result | Scope |
|---|---|---|---|
| Core + CLI Unit & Race Tests | `go test -race ./...` | **PASS** | `ais/core` (state, locks, settings, usage cache, service lifecycle, doctor), `ais/internal/ais` (adapters, discovery, identity, menu, snapshots, usage parser/renderer) |
| CLI Subprocess E2E | `python3 tests/e2e.py` | **PASS (27/27)** | Passthrough argv/stdin/cwd/signals, concurrent sessions, rollback, kill recovery, linking, install/uninstall, PTY menus, parallel usage |
| Antigravity Probe Tests | `python3 tests/test_agy_probe.py` | **PASS (5/5)** | Override rejection, flag rejection, timeout inconclusive |
| Static Analysis | `go vet ./...` & `.tools/golangci-lint run ./...` | **PASS (0 issues)** | Root Go packages |
| Desktop Go Service Unit & Race Tests | `cd desktop && go test -race ./...` | **PASS (4/4)** | Empty/single/61-profile scale (`69.15ms` bootstrap), quick switch + rapid switch + rollback, rename/remove, input validation, duplicate identity detection, depleted 0% vs partial usage error vs unsupported provider, concurrent CLI `state.json` update, goroutine leak check |
| Frontend Typecheck & Production Build | `cd desktop/frontend && npx tsc --noEmit && npm run build` | **PASS** | Strict TypeScript check + Vite production bundle |
| Live App Visual & Runtime Verification | `AIS_QA_SNAPSHOT_PATH` + `benchmark.py` + `full_bench.py` | **PASS** | Real `WKWebView` snapshots in Compact Dark, Mini Dark, Compact Light, Mini Light; real startup/memory/CPU/teardown measurements |

## Known Issues & Limitations

1. **Platforms Tested**:
   - Built and runtime-verified on **macOS 15.6.1 (`darwin/arm64`)**.
   - **Windows and Linux** Desktop builds are NOT runtime-tested in this environment (no Windows/Linux display server or WebKitGTK/WebView2 runtime available here). Windows/Linux frameless window layout (`Frameless: true`) and native build scripts are included by design but require native host verification.
2. **Provider Usage Support**:
   - `Antigravity` (`agy 1.5.27`, macOS only) and `Codex` (`>= 0.172.0`) expose live usage via official CLI commands.
   - `Claude Code` does not expose an AIS usage adapter; Desktop displays `unavailable · native /usage` rather than fabricating `0%`.
3. **Interactive OAuth Flow**:
   - Desktop executes official CLI OAuth (`codex login`, `claude auth login --claudeai`, `agy acp --login`) in-process with context cancellation. Live upstream OAuth flows still depend on the provider's official browser/CLI login flow and were verified with fixture binaries in automated tests (not real upstream logins during QA).
4. **macOS Code Signing**:
   - Release builds use local ad-hoc signing (`codesign --sign -`). Distribution outside the build machine without Apple Developer ID notarization requires right-click -> Open on macOS Gatekeeper.
