# AIS Desktop & CLI Performance Benchmark Report

## Test Environment

- **Date**: 2026-12-10
- **OS**: macOS 15.6.1 Sequoia (Build 24G90), `darwin/arm64`
- **Hardware**: Apple M1 Pro, 16 GB RAM
- **Toolchain**: Go `1.25.2`, Wails `v3.0.0-beta.30`, Vite `8.4.2`, Apple clang `17.0.0`
- **Test Fixture**: Isolated temporary `AIS_HOME` with 9 profiles (7 Antigravity + 2 Codex) and cached quota JSON, with `refreshPolicy: "manual"` to measure pure idle baseline.
- **Methodology**:
  - Startup latency measured using a compiled Swift `CGWindowListCopyWindowInfo` probe polling every 5 ms from `exec` until the app window (`kCGWindowLayer == 0`) appeared onscreen.
  - Memory measured after 3.5 s idle settle using both macOS `footprint` (physical dirty + compressed footprint matching Activity Monitor) and `ps -o rss` across `ais-desktop` AND all WebKit helper processes (`WebKit.WebContent`, `WebKit.GPU`, `WebKit.Networking`).
  - CLI memory measured via `/usr/bin/time -l` (`maximum resident set size`), and CLI warm latency measured across 20 runs.

## Results vs Targets

| Metric | Target | Measured | Status |
|---|---|---|---|
| CLI binary size (`dist/ais`) | ≤ 5 MB | **2.85 MiB** | PASS |
| CLI RAM (`ais ls` max RSS) | ≤ 10 MB | **8.11 MiB** | PASS |
| CLI warm startup (`ais --version`, median of 20) | ≤ 20 ms | **5.39 ms** (`ais ls`: **34.68 ms**) | PASS |
| Desktop executable (`desktop/bin/ais-desktop`) | ≤ 15 MB | **8.41 MiB** | PASS |
| Desktop `.app` bundle (`desktop/bin/AIS.app`) | ≤ 15 MB | **10.04 MiB** | PASS |
| Frontend bundle (`JS + CSS` minified) | < 100 KB | **79.37 KB** (`64.82 KB` JS + `14.55 KB` CSS; `83.19 KB` incl. HTML) | PASS |
| Desktop first-run startup (window onscreen) | — | **520.4 ms** | Measured |
| Desktop warm startup (median of 3 runs) | ≤ 500 ms | **417.5 ms** (`417.5`, `422.0`, `404.6 ms`) | PASS |
| Desktop idle physical footprint (all processes) | ≤ 80 MB | **65.50 MiB** (`29.0` Go/AppKit + `19.0` WebContent + `12.0` WebKit.GPU + `5.5` WebKit.Networking) | PASS |
| Desktop unadjusted RSS (incl. shared dyld cache) | — | **175.86 MiB** (`95.58` app + `34.92` WebContent + `29.97` GPU + `15.39` Networking) | Measured |
| CPU idle (3 consecutive 1s samples after settle) | ~0% | **0.6% -> 0.0% -> 0.0%** | PASS |
| Background AIS processes after close | 0 | **0** | PASS |
| 61-profile `GetBootstrap()` (`-race` test) | — | **69.15 ms** | Measured |
| Runtime operation cost | $0 | **$0** | PASS |

## Optimizations Applied

1. **Zero-dependency Shared Core (`ais/core`)**: Kept root `go.mod` pure Go stdlib so CLI binary remains 2.85 MiB and never imports GUI packages.
2. **No Frontend Framework / No External Assets**: Removed default template fonts/images; pure TypeScript + CSS compiles in ~63 ms to 79.37 KB JS+CSS.
3. **Go GC & Memory Tuning**: `debug.SetGCPercent(50)` and `debug.SetMemoryLimit(24 << 20)` in `desktop/main.go` reduced main process physical footprint from 31.0 MiB to 29.0 MiB.
4. **Event-driven File Sync**: `fsnotify` on `AIS_HOME` + `WindowFocus` check avoids continuous polling (`0.0%` idle CPU).
5. **Lazy Discovery on `Other` Tab**: `GetBootstrap()` skips scanning all `$PATH` binaries and `/Applications` until the user clicks the `Other` tab or runs `Diagnostics`.
6. **Targeted DOM Updates**: `ais:usage-update` updates only the matching `[data-usage-key]` account row without rebuilding the list.
