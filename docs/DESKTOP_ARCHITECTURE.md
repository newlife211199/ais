# AIS Desktop Architecture

## Shared Go Core

AIS CLI and AIS Desktop share a single Go Core package (`ais/core`) with zero duplicated business logic and zero third-party Go dependencies in the root module (`go.mod`):

```text
AIS CLI (cmd/ais + internal/ais)       AIS Desktop (desktop/)
   │                                      │
   │  TTY / PTY / execNative              │  Vanilla TS + CSS + Vite
   │                                      │  Wails 3 Bindings (AISDesktopService)
   └──────────────────┬───────────────────┘
                      │
                ais/core (stdlib only)
                      │
     ┌────────────────┼────────────────┐
     │                │                │
 Store & Locks    Adapters & Links   Usage & Doctor
     │                │                │
     └────────────────┴────────────────┘
                      │
          ~/.ais (state.json, profiles/,
         usage-cache.json, desktop-settings.json)
```

## Key Design Decisions

1. **Zero GUI Dependencies in CLI**: Root `go.mod` remains pure Go standard library (`module ais`, `go 1.25.0`). `desktop/go.mod` is a separate module (`module ais-desktop`) importing `ais/core` via `replace ais => ..` alongside pinned `github.com/wailsapp/wails/v3 v3.0.0-beta.30` and `github.com/fsnotify/fsnotify v1.10.1`.
2. **No Subprocess CLI Calls for Business Logic**: Desktop invokes `core.Service` directly through Wails 3 bindings (`AISDesktopService`). Official provider CLIs (`codex`, `claude`, `agy`) are invoked only where the Core adapter delegates native OAuth login, auth status, or quota queries.
3. **No Local HTTP/WebSocket Server or Daemon**: Frontend communicates directly over Wails 3's embedded WebView IPC bridge. No background daemon or system tray process runs after the window closes (`ApplicationShouldTerminateAfterLastWindowClosed: true`).
4. **Shared Data & Concurrency**:
   - `state.json` (version 1, `DisallowUnknownFields`) is shared between CLI and Desktop using advisory file locks (`state.lock`) and atomic write-sync-rename (`AtomicWrite`).
   - `usage-cache.json` and `desktop-settings.json` live alongside `state.json` in `AIS_HOME` with `0600` permissions and separate locks, preserving 100% compatibility with CLI's strict `state.json` schema.
   - `fsnotify` watches `AIS_HOME` for external `state.json` updates (e.g. CLI switching accounts) and emits `ais:state-changed` to the WebView with zero polling.
5. **Single Window, Two Modes**: Compact Mode (`420 × 480`) and Mini Mode (`300 × 195`) share a single `WebviewWindow`, single WebView, single Go Core, and single frontend state object.
