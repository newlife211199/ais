# AIS design — 2026-12-09

AIS is a local account selector, not an AI client. Go standard library only;
JSON registry; no network code, database, proxy, telemetry, daemon or paid CI.

## Decision

Use provider-supported configuration roots, with a tiny PATH shim that execs
the installed native executable. Global auth-file swapping is rejected because
running clients may refresh or reread it. Changing HOME is rejected because it
changes unrelated tools, hooks, SSH and shell behavior and does not isolate Keychain.

The public commands are the requested menu/add/ls/rm/login/doctor and provider
selectors. Installation is a local script, not a new public command. The same
binary is linked as codex/claude/agy. No selected profile means native passthrough.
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
Antigravity: registered adapter with actionable unsupported result. Installed agy
1.5.27 and official documentation expose shared Keychain auth. Undocumented binary
strings are not proof of independent credential and refresh behavior. Native agy
continues to work via passthrough; AIS never swaps its shared credentials.
The 1.5.27 empty-root experiments and native interactive fallback are recorded in
[ANTIGRAVITY.md](ANTIGRAVITY.md). Authentication/status also check capability at
the adapter boundary. Unsupported saved profiles make doctor fail; unregistering
them is allowed because it retains credentials and does not call native login.

## Acceptance

Unit tests: validation, corrupt JSON, atomic writes, concurrent updates, snapshots,
credential exclusion, rollback. Subprocess E2E: original argv/cwd/env/stdin/output,
exit/signal behavior, concurrent profile runs, re-login, removal, restart, crash,
install/uninstall, symlink rejection. Fixtures test orchestration, NOT real OAuth.
Live isolated no-login probes test local CLI configuration boundaries. Human OAuth
and eventual refresh require separate evidence and remain explicitly pending.
