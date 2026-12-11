# AIS Desktop Acceptance Checklist

Date: 2026-12-10 · Platform verified: macOS 15.6.1 (`darwin/arm64`, Apple M1 Pro)

- [x] Shared Go Core (`ais/core`) used by both CLI (`cmd/ais`) and Desktop (`desktop/`) with zero duplicate business logic
- [x] CLI binary remains pure Go stdlib (`2.85 MiB`), zero GUI imports, all CLI unit/race/E2E/lint checks passing
- [x] Desktop built with Wails 3 (`v3.0.0-beta.30`), Vanilla TypeScript, pure CSS variables, semantic HTML, Vite (`79.37 KB` JS+CSS)
- [x] Zero forbidden frameworks/services (no Electron, Tauri, React/Vue/Svelte, Tailwind, DB, HTTP/WS server, daemon, telemetry, or paid services)
- [x] Compact Mode (`420 × 480`, resizable) implemented and verified via live screenshot
- [x] Mini Mode (`300 × 195`, single window/WebView, `Switch ⌄` inline dropdown, Always-on-Top pin) implemented and verified via live screenshot
- [x] Dark Mode, Light Mode, and System Theme supported via exact design tokens
- [x] Quick Switch (1-click, no confirmation popup, state updated only on Core confirmation, preserves prior state on failure)
- [x] Account Management (list, search, sort, add/link/re-login with cancel, rename, remove, unlinked discovery, Original CLI `default`, details drawer, duplicate identity indicator)
- [x] Usage Monitor (5h & weekly quotas, model selector, reset times, cached & stale indicators, per-account error & refresh, parallel refresh all, never shows fake `0%` for unsupported providers)
- [x] Settings, Diagnostics (`ais doctor` offline & `--auth`), and About in-window modal
- [x] Window management (Compact/Mini resize, Always on Top, remember size/position, multi-monitor offscreen recovery, Minimize, Close exits cleanly with 0 background processes)
- [x] CLI & Desktop concurrent state safety (`state.lock`, `AtomicWrite`, `fsnotify` sync)
- [x] Performance targets met on macOS `darwin/arm64` (2.85 MiB CLI, 8.41 MiB Desktop binary / 10.04 MiB `.app`, 417.5 ms warm startup, 65.50 MiB physical footprint incl. WebKit helpers, 0.0% idle CPU, 0 processes after close)
- [ ] Windows & Linux Desktop runtime verification (pending access to native Windows/Linux hosts)
