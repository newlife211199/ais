<div align="center">
  <img src="desktop/build/appicon.png" alt="AIS Logo" width="88" />
  <h1>AIS — AI Switch</h1>
  <p><strong>Lightweight local account switcher & live quota monitor for Codex CLI, Claude Code, and Antigravity</strong></p>

  <p>
    <a href="https://github.com/newlife211199/ais/actions/workflows/ci.yml"><img src="https://github.com/newlife211199/ais/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/newlife211199/ais/releases"><img src="https://img.shields.io/github/v/release/newlife211199/ais?include_prereleases&label=release" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT" /></a>
    <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg" alt="Go Version" /></a>
  </p>

  <p>
    <a href="README.md">English</a> · <a href="README.vi.md">Tiếng Việt</a> ·
    <a href="#cli-in-action">CLI Demo</a> · <a href="#ais-desktop-preview">Desktop Preview</a> · <a href="#installation">Install</a>
  </p>
</div>

**AIS (AI Switch)** lets you manage multiple accounts and monitor live quotas for **Codex CLI**, **Claude Code**, and **Antigravity (`agy`)** without touching original configurations.

It includes both a zero-dependency **Go CLI + process-replacing PATH shim** and an optional ultra-lightweight **AIS Desktop** app (Wails v3 + Vanilla TypeScript). No proxy, no local server, no database, no telemetry, and no background daemon required for the CLI.

> **Project Status:** Release candidate (`0.1.0-rc9`). Codex, Claude Code, and Antigravity have isolated adapters. Antigravity directory boundaries and two live AIS OAuth profiles have been validated on macOS (`agy` 1.5.27); interactive onboarding and long-running native refresh remain acceptance gates. See [ACCEPTANCE.md](docs/ACCEPTANCE.md) and [ANTIGRAVITY.md](docs/ANTIGRAVITY.md).

---

## CLI in Action

Interactive arrow-key account menu, parallel live quota probing (`ais usage`), and smart highest-quota auto-switching (`ais codex --best`):

<p align="center">
  <img src="docs/screenshots/cli-demo.gif" alt="AIS CLI Demo — interactive menu, parallel quota view, and --best switch" width="760" />
</p>

---

## AIS Desktop Preview

Compact (`420 × 480`) and Mini (`300 × 195`, Always-on-Top) modes with Dark & Light themes, menu bar / tray quick switch, and live `fsnotify` sync with the CLI:

<p align="center">
  <img src="docs/screenshots/desktop-tour.gif" alt="AIS Desktop Tour — Compact Dark, Compact Light, and Mini Mode" width="760" />
</p>

<details>
<summary><strong>View full-resolution static screenshots (Dark & Light)</strong></summary>

| Compact Mode (Dark) | Compact Mode (Light) |
| :---: | :---: |
| ![AIS Desktop Compact Dark](docs/screenshots/compact-dark.png) | ![AIS Desktop Compact Light](docs/screenshots/compact-light.png) |

| Mini Mode (Dark) | Mini Mode (Light) |
| :---: | :---: |
| ![AIS Desktop Mini Dark](docs/screenshots/mini-dark.png) | ![AIS Desktop Mini Light](docs/screenshots/mini-light.png) |

</details>

See [docs/DESKTOP_GUIDE.md](docs/DESKTOP_GUIDE.md) and [docs/DESKTOP_ARCHITECTURE.md](docs/DESKTOP_ARCHITECTURE.md) for Desktop installation, keyboard shortcuts, and architecture details.

---

## Features

- **Isolated Account Switching:** Uses native provider-supported config roots (`CODEX_HOME`, `CLAUDE_CONFIG_DIR`, `--app_data_dir`) so each profile keeps its own credentials and session history without overwriting original configs.
- **Native CLI Passthrough (`exec`):** When running `codex`, `claude`, or `agy`, AIS shims resolve the real binary on `PATH` and `exec` into it with full argv, TTY, working directory, signals, and exit status intact.
- **Unified Interactive Menu:** Run `ais` for an arrow-key terminal menu with provider color coding, quick numeric selection, live usage view (`u`), add/link (`a`), and account management (`m`).
- **Parallel Native Quota Probing (`ais usage`):** Queries quota directly from official CLIs (`agy usage --json`, `codex app-server --stdio`, and `claude` `statusLine`/PTY `/usage`) in parallel without storing or parsing tokens.
- **Smart Auto-Switch (`--best`):** Pick the profile with the highest remaining quota via `ais codex --best`, `ais claude --best`, or `ais agy --best`.
- **Discover & Link Existing Accounts:** Detect and link existing `agy2`–`agyN` launchers or external `CODEX_HOME` / `CLAUDE_CONFIG_DIR` directories (`--from <dir>`) without copying tokens.
- **Project Pinning (`.aisrc`) & Per-Session Overrides:** Pin provider profiles per project directory (`ais pin`), run one-off isolated commands (`ais run`), or export shell variables (`ais env`).
- **Safe Asset Sync (`ais sync`):** Selectively copy non-credential settings, skills, hooks, and MCP definitions between profiles with `--dry-run` support.
- **AIS Desktop App (`desktop/`):** Compact (`420 × 480`) and Mini (`300 × 195`, Always-on-Top) modes, system tray menu, live `fsnotify` sync with the CLI, quota alerts, and native OAuth flows.

---

## Installation

### Quick Install on macOS (Universal Package)

The Universal archive contains a single binary for Apple Silicon and Intel with no Go, admin privileges, or network access required at install time:

```sh
make package
tar -xzf dist/ais-macos-universal-0.1.0-rc9.tar.gz
cd ais-macos-universal-0.1.0-rc9
sh install.sh
```

Open a **new Terminal** and run `ais doctor`. The installer adds a marked line to `~/.zshrc` (or bash startup file) and never replaces your original CLI binaries or account data. Local packages are not Apple-notarized.

### Build & Install from Source (macOS / Linux)

Requires official CLIs installed independently (baseline tested: Codex >= 0.172.0, Claude Code >= 2.1.334) and **Go >= 1.25** to build:

```sh
make build
sh scripts/install.sh ./dist/ais
```

Open a new Terminal to use `ais`. You can customize the install directory with `AIS_INSTALL_DIR=/absolute/path`. If you have conflicting shell aliases or functions, inspect `type -a ais codex claude agy`.

### Install on Windows (PowerShell, Experimental)

Requires official CLIs (`.exe`) installed independently.

**Option 1: Prebuilt binary (no Go required)**

Download `ais-windows-amd64.exe` (or `ais-windows-arm64.exe` for ARM64) from [GitHub Releases](https://github.com/newlife211199/ais/releases). If you cloned this repo, run the local installer:

```powershell
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 .\ais-windows-amd64.exe
```

Or install manually in PowerShell without cloning the repo (creates NTFS hardlink shims without requiring Administrator privileges and prepends `%LOCALAPPDATA%\ais\bin` to your User `PATH`):

```powershell
$binDir = "$env:LOCALAPPDATA\ais\bin"
New-Item -ItemType Directory -Path $binDir -Force | Out-Null
Copy-Item .\ais-windows-amd64.exe "$binDir\ais.exe" -Force
foreach ($name in "codex.exe", "claude.exe", "agy.exe") {
    New-Item -ItemType HardLink -Path "$binDir\$name" -Target "$binDir\ais.exe" -Force | Out-Null
}
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
[Environment]::SetEnvironmentVariable("Path", "$binDir;$userPath", "User")
```

**Option 2: Build & Install from Source (Windows)**

Requires **Go >= 1.25**:

```powershell
go build -trimpath -ldflags="-s -w -X ais/internal/ais.Version=0.1.0-rc9" -o dist\ais.exe .\cmd\ais
powershell -ExecutionPolicy Bypass -File scripts\install.ps1 .\dist\ais.exe
```

Open a **new terminal** and run `ais doctor`. You can customize the install directory with `$env:AIS_INSTALL_DIR = "C:\path\to\ais"`. Verify with `where.exe ais codex claude` that `%LOCALAPPDATA%\ais\bin` appears before your native `.exe` CLI paths.

> **Windows notes:** Shims (`codex.exe`, `claude.exe`) must be hardlinks or symlinks to `ais.exe` (not plain file copies). Windows support is experimental (ACLs, console/signals, and E2E are not runtime-certified; CLI uses the numbered text menu; managed `agy` profiles require macOS).

### Build AIS Desktop

Requires **Go >= 1.25** and **Node.js >= 20** (plus `webkit2gtk-4.1`/`gtk3` on Linux, or MinGW/MSVC + WebView2 runtime on Windows; macOS uses native Cocoa/WebKit):

```sh
cd desktop/frontend && npm ci && cd ../..
make desktop-build
```

On Windows PowerShell (experimental, not runtime-tested):

```powershell
cd desktop\frontend; npm ci; npx tsc --noEmit; npm run build; cd ..
$env:CGO_ENABLED = "1"
go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui -X main.Version=0.1.0-rc9" -o bin\ais-desktop.exe .
```

The built app is output to `desktop/bin/AIS.app` (macOS), `desktop/bin/ais-desktop` (Linux), or `desktop\bin\ais-desktop.exe` (Windows). See [docs/DESKTOP_BUILD.md](docs/DESKTOP_BUILD.md) and [docs/DESKTOP_GUIDE.md](docs/DESKTOP_GUIDE.md).

---

## CLI Usage

```sh
ais                                 # Interactive menu to pick an account and launch its CLI
ais add [provider name]             # Choose provider, name profile, run official OAuth login
ais add codex acc2 --from ~/.codex-b   # Link an existing CODEX_HOME without copying tokens
ais add claude c2 --from ~/.claude-b   # Link an existing CLAUDE_CONFIG_DIR without copying tokens
ais add agy agy2                    # Link a verified agy2 launcher without copying tokens

ais ls [--json]                     # List profiles and active selections (alias: list)
ais rename [provider old new]       # Rename an existing profile (alias: mv)
ais rm [provider name]              # Unregister a profile (retains session data)
ais login [provider name]           # Reauthenticate in a fresh isolated directory
ais doctor [--auth] [--json]        # Local diagnostics (never reads or prints tokens)
ais usage [--json]                  # Live quota for Antigravity, Codex, and Claude profiles
ais gc [--yes] [--logout] [--json]  # Inspect or clean up retained profile roots

ais current [provider] [--json]     # Print active profile (respects .aisrc)
ais run <provider> <name> -- ...    # Run one CLI session with a profile without changing global state
ais env <provider> [name] [--json]  # Print shell export/unset commands for a profile
ais pin <provider> <name>           # Pin a profile in ./.aisrc for the current project
ais unpin <provider>                # Remove a provider pin from ./.aisrc
ais sync <provider> <target|--all>  # Sync settings/skills/hooks safely (--dry-run, --force, --only)
ais completion <zsh|bash>           # Generate zsh or bash shell completion script

ais codex [name|--best]             # Select Codex profile (or highest-quota with --best)
ais claude [name|--best]            # Select Claude profile (or highest-quota with --best)
ais agy [name|--best]               # Select Antigravity profile (or highest-quota with --best)

codex                               # Runs native CLI with the selected AIS profile
claude
agy
```

Use `default` to return any provider to its original native configuration:

```sh
ais codex default
ais claude default
ais agy default
```

Set `NO_COLOR=1` to disable ANSI terminal colors. Profile names must be 1–48 lowercase alphanumeric characters, `-`, or `_`, starting with a letter or digit.

---

## How It Works & Security Boundaries

- **Minimal Metadata (`~/.ais/state.json`):** Stores only provider names, profile labels, random 128-bit directory IDs, and active selections. Set `AIS_HOME` to override the location (must be an absolute private path).
- **Private Permissions & Locking:** Directories use `0700` and state files use `0600` on macOS/Linux, with symlink rejection (`O_NOFOLLOW`), advisory locking, and `fsync` + atomic rename.
- **No Token Handling:** Credentials stay inside native profile roots (`~/.ais/profiles/<id>`) or OS Keychains managed by the official CLI. AIS never parses, logs, or transmits tokens.
- **Session Isolation:** Switching profiles affects **subsequent launches** across terminals sharing `AIS_HOME`. Already-running sessions keep their inherited root. Removing a profile (`ais rm`) unregisters it without deleting retained roots beneath active sessions.
- **Platform Support:** Native E2E tested on macOS ARM64; Intel macOS tested via Rosetta; Linux/Windows CLI targets are cross-built (Windows ACLs/console/E2E are experimental).

For full details, see [SECURITY.md](SECURITY.md), [docs/DESIGN.md](docs/DESIGN.md), [docs/RESEARCH.md](docs/RESEARCH.md), and [docs/SECURITY.md](docs/SECURITY.md).

---

## Uninstalling & Removing Credentials

1. Return all providers to `default` and remove PATH integration:

   **macOS / Linux:**
   ```sh
   ais codex default
   ais claude default
   ais agy default
   sh scripts/uninstall.sh
   ```

   **Windows (PowerShell):**
   ```powershell
   ais codex default
   ais claude default
   powershell -ExecutionPolicy Bypass -File scripts\uninstall.ps1
   ```
   *(If you installed manually without `uninstall.ps1`, remove `%LOCALAPPDATA%\ais\bin` from your User `PATH` and delete `%LOCALAPPDATA%\ais`.)*

2. Open a new terminal. The uninstaller removes only the marked AIS PATH integration and keeps `~/.ais` (`%USERPROFILE%\.ais` on Windows) intact so running sessions are not disrupted.
3. To completely purge credentials after closing **all** native/AIS sessions, log out via each provider's native CLI at each root (`CODEX_HOME="$HOME/.ais/profiles/<id>" codex logout`, `CLAUDE_CONFIG_DIR="$HOME/.ais/profiles/<id>" claude auth logout` — or `$env:CODEX_HOME = "$env:USERPROFILE\.ais\profiles\<id>"` in PowerShell) before deleting `~/.ais` (`%USERPROFILE%\.ais`).

---

## Development & Testing

```sh
make vet            # Run go vet across root module
make test           # Unit/race tests + Python subprocess E2E + probe tests
make desktop-test   # Desktop go vet + race tests + TypeScript typecheck
make coverage       # Merged Go + subprocess coverage
make release        # Cross-build CLI binaries (macOS, Linux, Windows)
make package-check  # Build macOS Universal package and test offline install/uninstall
```

---

## Contributing

Contributions are welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and our [Code of Conduct](CODE_OF_CONDUCT.md) before opening an issue or pull request.

## License

AIS is open-source software licensed under the [MIT License](LICENSE).
