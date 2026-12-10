# Account Rename Design — 2026-12-10

## Goal

Allow users to rename an existing registered AIS account (`profile.Name`) without changing its immutable profile directory (`profile.ID`), breaking active sessions, or breaking linked Antigravity slots (`agyN`).

## CLI & Interactive Interface

Add `rename` with `mv` as an alias in `internal/ais/app.go`:

- **Direct form:** `ais rename <provider> <old> <new>` (or `ais mv <provider> <old> <new>`)
- **Interactive form:** `ais rename` (or `ais mv`) with no extra arguments
  1. Reads `state.json`, sorts profiles via `sortProfiles(st.Profiles)`, and opens `choose` with `<provider> / <name>` entries (reusing the same account picker behavior as `rm` and `login`; cancelling with `q`/Esc/Ctrl+C exits cleanly with no changes).
  2. Prompts for the new name via `a.line("New profile name (lowercase letters, numbers, - or _): ")`.
- **Argument validation:** Any argument count other than `1` or `4` returns `errors.New("usage: ais rename [provider old new]")` (or `ais mv [provider old new]` matching the invoked subcommand).
- **Help text:** Add `ais rename [provider old new]  Rename an account (alias: mv)` to `help` in `internal/ais/app.go`.

## Validation & Error Handling

Before mutating state:

1. Validate `provider` via `adapterFor(provider)` (supports `codex`, `claude`, `agy`). Like `rm`, renaming registry metadata does not require the native binary to be runnable on the current OS.
2. Validate both `oldName` and `newName` with `validName` (1–48 characters matching `^[a-z0-9][a-z0-9_-]{0,47}$`, excluding `"default"`). On failure, return `"invalid profile name: use 1–48 lowercase letters, numbers, - or _; 'default' is reserved"`.
3. If `oldName == newName`, return an error (`"new profile name must differ from current name"`).

Inside `store.update` (protected by `state.lock`):

1. Find `oldName` in `st.Profiles` for `provider`. If absent, return `"profile not found"`.
2. Check if `newName` already exists in `st.Profiles` for `provider`. If present, return `"profile already exists"`.
3. Validate the profile directory via `a.s.profileRoot(oldProfile)` (ensures `privatePath` directory invariants hold).
4. Update `.ais-profile.json` inside `root` using `atomicWrite` with `{Provider: provider, Name: newName, ID: oldProfile.ID}` (preserving `0600` permissions via `os.CreateTemp`). If updating `.ais-profile.json` fails, return the error before modifying `state.json`.
5. Update `st.Profiles[i].Name = newName` and, if `st.Active[provider] == oldName`, update `st.Active[provider] = newName`.
6. Let `store.update` validate `st`, increment `Revision`, and atomically write `state.json`.

Note: Running sessions use `CODEX_HOME`, `CLAUDE_CONFIG_DIR`, or `AIS_AGY_PROFILE_ROOT` pointing to `~/.ais/profiles/<ID>`. Since `<ID>` does not change, active sessions continue uninterrupted and `inheritedRoot` keeps matching.

On success, print:
`Renamed <provider> / <oldName> to <newName>.`

## Linked Antigravity Slot Discovery

Linked `agyN` accounts (e.g., `agy2`) store `{"app_data_dir":"antigravity-cli-2"}` in `.ais-agy-link.json` inside their profile root. Renaming `agy2` to another valid name (e.g., `work`) preserves `.ais-agy-link.json`, so `ais agy work` and `ais usage` continue using `antigravity-cli-2`.

To prevent `ais doctor` (`printInstalled` in `internal/ais/discovery.go`) from reporting a renamed linked slot as unregistered (`existing account; ais add agy agy2`):

- In `printInstalled()`, build `registered` for `agy` profiles by recording both `profile.Name` and, when `a.s.profileRoot(profile)` and `agyDataRoot(root, a.home)` return a non-empty `linkedDir` (e.g., `antigravity-cli-2`), the corresponding slot name `"agy" + strings.TrimPrefix(linkedDir, "antigravity-cli-")`.

## Testing Strategy

Add unit tests covering:

- Renaming an inactive profile and an active profile (verifying `state.Profiles`, `state.Active`, and `.ais-profile.json` are updated while `profile.ID` and credentials/files inside the root remain intact).
- Using the `ais mv` alias directly.
- Interactive `ais rename` via stdin (selecting an account and entering a new name, plus menu cancellation).
- Validation failures: invalid arg counts, unknown provider, invalid `old` or `new` name, `"default"`, `old == new`, missing `old` profile, colliding `new` profile.
- Renaming a linked `agy2` profile to `work`: verifying `.ais-agy-link.json` still resolves `antigravity-cli-2` and `ais doctor` reports `agy2` as `AIS profile registered`.
