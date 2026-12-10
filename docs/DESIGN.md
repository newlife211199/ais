# AIS design — 2026-12-09

AIS is a local account selector, not an AI client. Go standard library only;
JSON registry; no AIS network client, database, proxy, telemetry, daemon or paid CI.

`ais usage` is a one-shot native quota check that never writes AIS state. For each registered
Antigravity profile, AIS validates its existing isolated root, then runs the
official `agy usage --json` under that root. It parses only model-group quota,
remaining fraction and reset time, suppresses native stderr, and never stores
quota snapshots or credentials. A failed check is marked unavailable; Codex,
Claude and other detected AI are not assigned fabricated zeroes. Native `agy`
may contact Google and refresh its own credentials. This command never switches
the selected profile and does not invoke model inference.

## Decision

Use provider-supported configuration roots, with a tiny PATH shim that execs
the installed native executable. Global auth-file swapping is rejected because
running clients may refresh or reread it. Changing HOME is rejected because it
changes unrelated tools, hooks, SSH and shell behavior and does not isolate Keychain.

The public commands are the requested menu/add/ls/rm/login/doctor and provider
selectors. Installation is a local script, not a new public command. The same
binary is linked as codex/claude/agy. No selected profile means native passthrough.
On macOS/Linux TTYs, AIS briefly switches its own menu input to noncanonical
mode for arrow keys, redraws only the small account list, and restores terminal
settings on selection, cancellation and handled termination signals. ANSI styles
are emitted only for supported interactive terminals unless `NO_COLOR` is set.
Pipe input and Windows retain the numbered text menu; native CLI sessions never
run inside AIS's menu renderer.
Nested CLI launches inherit their parent managed root even after global selection
changes or removal; validated provider metadata identifies retained roots.
Arguments, terminal, cwd, stdin/stdout/stderr, signals and exit status are preserved
by exec on macOS/Linux. Windows is a compile target, not a certified release.

Registry: ~/.ais/state.json, version 1, profile names and immutable random directory
IDs only. Credentials belong to native clients inside private profile roots or
their native OS credential stores. Writes use a process lock, temporary file,
fsync and atomic rename. Corrupt/unknown state fails closed; never silently reset.

Every add and re-login creates a NEW root and uses native OAuth. Only a successful
login and native status check commits the profile to state. The old root is never
changed. Switching changes only state.json. Removing unregisters a profile; roots
are retained so existing sessions and refreshes keep working. Offline purge after
closing native sessions is explicit in uninstall documentation. No PID guessing,
no inherited-lock assumptions, no deletion beneath running native clients.

Configuration assets are seeded from the original provider configuration, not
from a different account. Known configuration files/directories are copied with
private permissions, preserving relative layout and following existing symlinks
with cycle detection. Native credential files and session history are excluded.
Claude global preferences are copied with account/auth fields removed. MCP server
definitions and project configuration are retained; provider-managed MCP OAuth
tokens are not cloned, so MCP services may require their own sign-in. Settings
are per-profile snapshots; originals are never written by AIS.

Known credential environment overrides are rejected in managed mode. Claude
profile/project settings are checked for known auth overrides. These checks do
not interpret every effective native configuration: Codex custom model providers,
managed policies/MDM and explicit native auth/config flags retain native meaning.
AIS selects an auth root; it does not force routing, billing or model selection.

## Adapter support boundary

Codex: CODEX_HOME, native `codex login` / `codex login status`; credential backend
is inherited from config; upstream scopes Keychain to canonical CODEX_HOME.
Claude: CLAUDE_CONFIG_DIR, native `claude auth login --claudeai` / status; support
claude.ai subscription OAuth only. Keyless Console/federation credentials outside
the configuration root cannot be isolated and are not supported.
Antigravity: managed adapter on macOS for agy 1.5.27. It prepends the verified
native `--app_data_dir` flag, forces native file-token storage, and uses official
`agy acp --login` only for authentication. Config under `~/.gemini` remains shared;
`settings.json` is snapshotted after rejecting credential fields. The earlier
blocked conclusion was corrected after inspecting agy2/agy3 launchers. Two AIS OAuth identities have been verified; interactive onboarding and native
refresh remain acceptance gates; see [ANTIGRAVITY.md](ANTIGRAVITY.md).

Discovery in `ais ls` and `ais doctor` scans known CLI names on absolute PATH
entries and known macOS app bundles in `/Applications` or `~/Applications`.
An `agyN` launcher is linkable only when its exact wrapper invokes the verified
native `agy` with file-token mode and a private existing token directory. AIS
stores only `antigravity-cli-N` in a private profile link file and dispatches the
native CLI to that directory. It never copies or owns the external credential;
removal leaves the original launcher and token intact. Unsupported discovered
AI products remain inventory only. `ais ls` keeps the account view compact with
an installation count; `ais doctor` prints the full discovered inventory.

## Acceptance

Unit tests: validation, corrupt JSON, atomic writes, concurrent updates, snapshots,
credential exclusion, rollback. Subprocess E2E: original argv/cwd/env/stdin/output,
exit/signal behavior, concurrent profile runs, re-login, removal, restart, crash,
install/uninstall, symlink rejection. Fixtures test orchestration, NOT real OAuth.
Live isolated no-login probes test local CLI configuration boundaries. Human OAuth
and eventual refresh require separate evidence and remain explicitly pending.
