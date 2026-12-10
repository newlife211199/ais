# Content-Based Account Discovery & Linking Design — 2026-12-10

## Goal

Replace rigid name-regex discovery (`^agy[2-9]...$`) with content- and configuration-based account discovery for Codex and Antigravity, allow linking any discovered external account into AIS under any user-chosen name without copying credentials, and automatically include unlinked discovered accounts in `ais usage` and `ais doctor`.

## Content-Based Discovery (`internal/ais/discovery.go`)

Add `discoveredAccount`:

```go
type discoveredAccount struct {
	Provider      string
	SuggestedName string
	DataDir       string
	Source        string
	PermissionOK  bool
}
```

Implement `discoverAccounts(home, pathEnv, self string) []discoveredAccount` without relying on profile-name regexes:

1. **Codex (`codex`) candidates:**
   - Scan direct entries in `home` whose name starts with `".codex"` (e.g., `.codex`, `.codex-account-b`, `.codex-account-3`, `.codex-work`).
   - Statically parse shell startup files (`~/.zshrc`, `~/.bashrc`, `~/.bash_profile`, `~/.zprofile`, `~/.profile` — regular non-symlink files up to 512 KiB, text inspection only, never executed) for `CODEX_HOME=<path>` assignments (including inside `alias <name>='...'` or `export CODEX_HOME=...`), expanding leading `~/` or `$HOME/` / `${HOME}/`. If defined inside an `alias <name>=...`, prefer `<name>` as `SuggestedName` and `"alias " + <name>` as `Source`.
   - Scan executable regular scripts (`<= 4096` bytes, excluding `ais` shims) on absolute `PATH` entries for `CODEX_HOME=<path>` combined with `codex` invocation; prefer the script basename as `SuggestedName` and `"wrapper " + <name>` as `Source`.
   - Validate each candidate directory: must be an existing non-symlink directory with no group/world write bits (`Mode().Perm()&0022 == 0`), containing an `auth.json` file that passes `privatePath(..., false)` (`0600`, non-symlink regular file).
   - Set `PermissionOK = (privatePath(dir, true) == nil)` (`0700` on Unix).

2. **Antigravity (`agy`) candidates:**
   - Scan direct entries in `~/.gemini` (any directory name, excluding the default `antigravity-cli` unless handled separately; keep arbitrary user-chosen names like `antigravity-cli-work` or `work-agy`) for an `antigravity-oauth-token` file passing `privatePath(..., false)`.
   - Scan executable regular scripts (`<= 4096` bytes, excluding `ais` shims) on absolute `PATH` entries that set `AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1` and pass `--app_data_dir=<rel>` or `--app-data-dir=<rel>` to `agy` (regardless of the wrapper script's filename).
   - Validate each candidate directory under `~/.gemini`: non-symlink directory containing `antigravity-oauth-token` (`privatePath(..., false)`). Set `PermissionOK = (privatePath(dir, true) == nil)`.

3. **Normalization & Deduplication:**
   - Resolve canonical path via `filepath.EvalSymlinks` (fallback `filepath.Clean`) to deduplicate entries pointing to the same directory, keeping the highest-signal source (wrapper > alias > directory scan).
   - Normalize `SuggestedName` into a valid AIS profile name (`1–48` chars of `[a-z0-9_-]`, fallback `"account"` if empty or `"default"`).
   - Keep `scanInstalled` and `canLinkAgySlot` working for existing CLI/App inventory and backward compatibility.

## Generalizing External Account Linking

1. **Antigravity (`.ais-agy-link.json` in `internal/ais/agy_link.go`):**
   - Relax `writeAgyLink` / `agyDataRoot` validation from `agySlotPattern` to any clean single-segment directory name inside `~/.gemini` (`rel != "" && rel != "." && rel != ".." && filepath.Base(rel) == rel && !strings.ContainsAny(rel, "/\\")`).
   - Preserve `privatePath(target, true)` (`0700`) enforcement on `~/.gemini/<rel>`.

2. **Codex (`.ais-codex-link.json` in `internal/ais/codex_link.go`):**
   - Store `{"codex_home":"<abs-dir>"}` inside `~/.ais/profiles/<ID>/.ais-codex-link.json` (`0600` via `atomicWrite`).
   - `codexDataRoot(root, aisProfilesBase)`: validates the link file via `privatePath(..., false)`, ensures `codex_home` is an existing absolute non-symlink directory outside `aisProfilesBase` with `Mode().Perm()&0022 == 0` and a valid `auth.json` (`privatePath(..., false)`).
   - Integrate `codexDataRoot` into:
     - `launch()` in `internal/ais/main.go` (so `CODEX_HOME` points directly to the linked external directory without copying `auth.json`).
     - `doctor()` in `internal/ais/doctor.go` (validates link target, `auth.json`, and runs `codex login status` against the linked directory).
     - `usage.go` (`codexUsageTargets`).
     - `addOrLogin(..., relogin=true)`: creates a new isolated AIS root without copying the link file, leaving the external directory untouched.
     - `remove()`: unregisters only from `state.json`, leaving the external directory untouched.

3. **`ais add` UX (`internal/ais/app.go`):**
   - Support `ais add <provider> <name> --from <dir>` (works for `codex` and `agy` using any valid profile name and any discovered/valid directory).
   - Keep `ais add agy <slot>` (matching `agySlotPattern`, without `--from`) working seamlessly.
   - In interactive `ais add` (no args): after choosing a provider, if unlinked discovered accounts exist for that provider, present a choice between linking each discovered account (prompting for profile name with `SuggestedName` as default on empty Enter) or signing in a new account via OAuth. When no unlinked accounts are found for that provider, preserve the existing prompt flow directly.

## Integrating Discovery into `ais doctor` and `ais usage`

- **`ais doctor` (`internal/ais/discovery.go`):**
  - After listing `Installed AI`, print any discovered external `codex` / `agy` accounts, showing:
    - `[AIS profile registered as <name>]` when its resolved path matches a registered profile in `state.json`.
    - `[existing account; ais add <provider> <suggested> --from <dir>]` when unlinked (plus `, chmod 700 recommended` if `!PermissionOK`).
- **`ais usage` (`internal/ais/usage.go`):**
  - Collect registered profiles first (resolving linked paths via `agyDataRoot` / `codexDataRoot`).
  - Append unlinked discovered accounts (`discoverAccounts`) whose resolved path is not already registered:
    - For Codex default `~/.codex` when not registered as a profile: label `"Original CLI"` (active if `st.Active["codex"] == ""`).
    - For other unlinked accounts: label `"<SuggestedName> (unlinked)"` (inactive).
    - Keep fallback for `$HOME/.codex` when 0 Codex profiles are registered and `$HOME/.codex` exists without `auth.json` (e.g., Keychain-backed Codex).

## Testing Strategy

- `internal/ais/discovery_test.go`:
  - Discovering arbitrary `~/.codex-*` directories, `CODEX_HOME` aliases in `~/.zshrc`, wrapper scripts on `PATH`, arbitrary `~/.gemini/<custom>` and `agy-work` wrappers, and deduplication.
  - Recognizing renamed/linked Codex and Antigravity accounts in `ais doctor`.
- `internal/ais/app_test.go`:
  - `ais add codex <custom> --from <dir>` and `ais add agy <custom> --from <dir>` (link without copying tokens, launch uses external root, `ais rm` preserves external root).
  - Interactive `ais add` selecting a discovered account and accepting default name.
- `internal/ais/usage_test.go` and `tests/e2e.py`:
  - `ais usage` automatically lists registered + unlinked discovered Codex accounts without duplicates and without mutating `state.json`.
