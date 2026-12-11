# AIS Desktop Installation & Usage Guide

## Installation (macOS)

1. Extract `dist/ais-desktop-macos-arm64-0.1.0-rc10.tar.gz`:
   ```sh
   tar -xzf ais-desktop-macos-arm64-0.1.0-rc10.tar.gz
   ```
2. Drag `AIS.app` to `/Applications` (or run directly from the extracted folder).
3. No Go, Node.js, or background service installation is required. Native CLIs (`codex`, `claude`, `agy`) and existing `~/.ais` state are used directly without modifying original configurations.

> Note: Local builds are ad-hoc signed (`codesign --sign -`). If macOS Gatekeeper prompts on first launch from an extracted archive, right-click `AIS.app` -> Open.

## Installation (Windows — Experimental)

Either use the 1-command installer (`irm https://raw.githubusercontent.com/newlife211199/ais/main/install.ps1 | iex`) or extract `ais-desktop-windows-<amd64|arm64>-<version>.zip` from [GitHub Releases](https://github.com/newlife211199/ais/releases) and run `ais-desktop.exe`. Requires the WebView2 Runtime (built into Windows 10/11). *(Not runtime-tested in this environment; managed Antigravity profiles require macOS.)*

## Installation (Linux — Build from Source, Experimental)

On Linux, build `ais-desktop` from source following [DESKTOP_BUILD.md](DESKTOP_BUILD.md) (requires `webkit2gtk-4.1` and `gtk3`) and run `desktop/bin/ais-desktop`. *(Not runtime-tested in this environment.)*

## Usage

### Compact Mode (420 × 480)
- **Quick Switch**: Click any inactive profile (or `Original CLI`) in the list to switch the active account for new CLI launches immediately.
- **Account Details**: Click `›` (or `✓` on the active row) to expand email, account directory, per-model reset times, and actions (`Refresh`, `Re-login`, `Rename`, `Remove`).
- **Model Selector**: Switch between model/limit groups (e.g., `Gemini`, `Claude / GPT`) via the dropdown below provider tabs.
- **Search & Sort**: Click the search icon (or press `/` / `⌘F`) to filter profiles and sort by Name, 5h left, or Week left.
- **Add / Link Account**: Click `+ Add` to sign in via official OAuth CLI or link a discovered unlinked directory (`agy2`–`agy6`, `--from ~/.codex-...`).
- **Refresh**: Click `↻` (or `⌘R`) to query live usage in parallel across Antigravity and Codex profiles.

### Mini Mode (300 × 195)
- Click the collapse icon in the titlebar (or press `⌘M`) to shrink the single window into a compact widget.
- Click the **Pin** icon to keep AIS floating above your editor/terminal (`Always on Top`).
- Click `Switch ⌄` on any provider card to change accounts in one click.

### Settings & Diagnostics
- Click `Manage` or `⚙` in the footer to configure Theme (`Dark` default / `Light` / `System`), Default Mode, Always on Top, Remember Size/Position, Usage Refresh Policy (`Every 3 min` default / `Manual` / `On launch` / `5m` / `15m` / `30m`), Show/Hide Email (enabled by default), and Mini Mode providers.
- Use the **Diagnostics** tab to run offline checks or native auth status checks (`ais doctor` / `ais doctor --auth`).
- **Top Bar & Background Mode**: AIS Desktop shows a top bar (menu bar / system tray) icon with quick account switching, quota refresh, mode toggles, and **Quit AIS**. By default, closing the window (`X`) hides it to the background without quitting; you can toggle **Show in top bar** and **Keep running in background on close** in **Settings → General**, or use **Quit AIS** / `⌘Q` to exit completely.
