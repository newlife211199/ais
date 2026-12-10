# Security boundaries

AIS trusts the OS user, their native CLI binaries, PATH, project configuration,
hooks and plugins. It is not a sandbox against other code running as that user.
A native CLI or plugin may log information under its own policy; AIS does not
capture login output into logs and never prints/parses stored provider tokens.
Native status output is inspected in memory to identify the sign-in method.

## Implemented controls

- Random 128-bit profile IDs; restricted ASCII labels; no labels in filesystem paths.
- Private root and state permissions; symlink rejection at AIS root, state file,
  lock file (Unix O_NOFOLLOW), profile parent and selected profile root.
- Strict JSON decoding, explicit version checking and reference validation.
  Invalid registry data is an error, never silently discarded.
- Kernel advisory writer lock; crash releases lock. Temporary file + fsync + atomic
  rename + parent-directory fsync on Unix. Readers see complete old/new state.
- Revision prevents a pending add from overriding a concurrent choice of default.
- Each re-login gets a fresh native root. Failed or killed login does not publish
  a registry change. Old, removed or interrupted roots may contain credentials;
  they are retained until offline native logout and deletion.
- CLI arguments are passed as an argv array. No eval, shell command construction,
  token rotation, credential cloning or network client in AIS. The optional
  `ais usage` command runs the official native `agy usage --json` separately
  for each registered profile; native stderr is suppressed and AIS persists no
  usage data. Native `agy` may refresh its own credential during this check.
- Claude known auth override environment/settings are rejected. Codex and Claude
  status must indicate supported OAuth, not merely any successful native status.
- Existing native binaries and original configuration files are never replaced.
  Installer operates only inside a marked installation directory.

## Important limits

- macOS/Linux permission checks do not certify Windows ACL privacy. Windows is
  experimental. Local admin/root and same-user malicious processes are out of scope.
- Explicit native login/logout or configuration flags preserve native behavior.
  They can change a running profile's credentials. Use `ais login` for fresh-root
  reauthentication. Managed policy/MDM and custom Codex model routing are not
  interpreted; selection is not an enforcement mechanism for identity or billing.
- Configuration snapshots may contain secrets already embedded in settings/MCP
  definitions. They receive private permissions, are never printed, and are not
  a mechanism for hiding secrets from the native client that needs them.
- POSIX atomic rename handles process crashes. Power loss/filesystem guarantees
  depend on the filesystem. Do not place AIS_HOME on an untrusted/shared filesystem.
- Removing an account from the menu is not revocation. Codex/Claude Keychain
  entries require native logout. Antigravity managed uses a private file; remove
  that root only after sessions close. Do not assume its `/logout` leaves the
  default shared Keychain untouched in file mode.
- Distinct roots do not prevent a provider from revoking other sessions of the
  same upstream account. Live expiration/refresh requires separate observation.
- Antigravity uses the native `--app_data_dir` and forced file-token mode on
  macOS agy 1.5.27. Empty-root isolation is observed; two AIS OAuth identities have been validated locally; interactive onboarding
  and long-running native refresh have not yet been validated. Other platforms
  and agy versions fail closed.
- Existing `agyN` accounts are linked only after wrapper, token file and directory
  permission checks. AIS records the external directory name, never the token.
  The native CLI can refresh its existing credential during `models` status checks.
  Unlinking or uninstalling AIS leaves that external credential untouched.

Never attach state roots, auth.json, .credentials.json, `.claude.json`, API keys or
OAuth callback URLs/codes to public bug reports. Report a minimal reproduction,
AIS/native CLI versions and redacted `ais doctor` diagnostics instead.
