# Changelog

## 0.1.0-rc10 (2026-12-11)

### Added
- **One-Command Installers**: Added `install.sh` (macOS/Linux CLI + macOS Apple Silicon `AIS.app`) and `install.ps1` (Windows CLI + `ais-desktop.exe` + Start Menu shortcut), with SHA256 verification against release checksums.
- **Windows Packaging & Install Scripts**: Added `scripts/install.ps1`, `scripts/uninstall.ps1`, offline `ais-windows-<version>.zip`, and cross-compiled `ais-desktop-windows-<amd64|arm64>-<version>.zip` (`CGO_ENABLED=0` pure Go build) in `scripts/package.sh`, `scripts/package-desktop.sh`, and `.github/workflows/release.yml`.

## 0.1.0-rc9 + AIS Desktop (2026-12-10)

### Added
- **Shared Core (`ais/core`)**: Extracted account registry, file locking, atomic writes, provider adapters (`codex`, `claude`, `agy`), snapshot seeding, discovery/linking, identity resolution, parallel usage probing, and diagnostics into a zero-dependency shared Go package used by both CLI and Desktop.
- **Persistent Usage Cache & Desktop Settings**: Added `usage-cache.json` and `desktop-settings.json` in `AIS_HOME` with `0600` private permissions, advisory locking, and atomic writes (never storing credentials or tokens).
- **AIS Desktop (`desktop/`)**: Ultra-lightweight Wails 3 (`v3.0.0-beta.30`) + Vanilla TypeScript + pure CSS + Vite desktop application:
  - **Compact Mode** (`420 × 480`, resizable) with provider tabs, model selector, sticky table header, scrollable account list, inline account details, search & sort, and status footer.
  - **Mini Mode** (`300 × 195`, single window & WebView) widget with Always-on-Top pin and inline `Switch ⌄` account dropdown.
  - **Quick Switch**, **Add / Link / Re-login** (cancellable native OAuth flow), **Rename**, **Remove**, **Diagnostics** (`doctor`), and **Settings** (System/Dark/Light theme, default mode, window bounds persistence, refresh policy, privacy email toggle).
  - **Live CLI Sync**: Event-driven `fsnotify` watcher on `AIS_HOME` + focus check keeps Desktop synchronized when CLI switches accounts.
- **Build & Packaging**: Added `scripts/build-desktop.sh`, `scripts/package-desktop.sh`, and `desktop-build` / `desktop-test` / `desktop-package` targets in `Makefile`.
- **Documentation & Evidence**: Added architecture, UI/UX, build, usage, benchmark, security, QA, acceptance docs, and live macOS screenshots in `docs/`.
