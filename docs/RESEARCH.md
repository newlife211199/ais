# Technical research — 2026-12-09

Research is separated from live validation. No model inference or billable model APIs are used. The Antigravity
follow-up invokes native `models` metadata commands and, since 0.1.0-rc8,
`agy usage --json` for registered accounts; native may contact Google
and refresh its existing credentials. AIS itself has no network client. Native OAuth may start
its own temporary callback listener; this is the provider's official login flow,
not an AIS server or background service.

| Provider | Installed CLI inspected | Isolation | Authentication / refresh owner | Status |
|---|---|---|---|---|
| Codex | 0.172.0 | `CODEX_HOME`; file or scoped native Keychain | `codex login`; native Codex refresh | Implemented; live sign-in validated |
| Claude Code | 2.1.334 | `CLAUDE_CONFIG_DIR`; per-directory Keychain | `claude auth login --claudeai`; native refresh | Implemented; live validation recorded in ACCEPTANCE.md |
| Antigravity | agy 1.5.27 | `--app_data_dir` + native file-token mode; macOS only | `agy acp --login`; native refresh | Adapter implemented; two AIS OAuth identities validated; interactive onboarding/refresh pending |

## Primary sources

- [Codex environment variables](https://learn.chatgpt.com/docs/config-file/environment-variables): `CODEX_HOME` controls config, authentication and native state.
- [OpenAI Codex auth storage source](https://github.com/openai/codex/blob/main/codex-rs/login/src/auth/storage.rs): file storage belongs to the Codex root; Keychain key derives from its canonical path. Native refresh uses its own storage synchronization. AIS does not implement refresh or transplant refresh tokens.
- [OpenAI login integration tests](https://github.com/openai/codex/blob/main/codex-rs/cli/tests/login.rs): upstream tests use temporary Codex roots and native credential backends.
- [Codex config reference](https://learn.chatgpt.com/docs/config-file/config-reference): model-provider and authentication configuration can override subscription use. AIS preserves native configuration and does not force model routing.
- [Claude authentication](https://code.claude.com/docs/en/authentication): separate configuration directories support multiple claude.ai logins and scope macOS Keychain entries. Keyless Console sign-ins outside that directory are excluded from AIS support. Native expiration/refresh remains Claude's responsibility.
- [Claude CLI reference](https://code.claude.com/docs/en/cli-reference): official auth login/status/logout; status reports the actual method, including `claude.ai`, `oauth_token` and `api_key`. Exit code zero alone does not prove subscription OAuth.
- [Claude settings](https://code.claude.com/docs/en/settings): settings, MCP, project state and account metadata reside in distinct files. AIS snapshots configuration and filters account fields in `.claude.json`; it never links that file to a global account.
- [Antigravity authentication](https://antigravity.google/docs/install/?tab=cli): CLI/App/IDE share credentials and use native secure storage; official OAuth, ADC and API-key paths are described.
- [Antigravity CLI reference](https://antigravity.google/docs/cli/reference/) and [CLI settings](https://antigravity.google/docs/cli/using/): reviewed before the local `agy2`/`agy3` wrappers exposed the working `--app_data_dir` form. Subsequent native tests established separate local credential roots; long-term refresh remains unobserved.

The user's existing `agy2`/`agy3` launchers revealed the correct interactive flag:
`--app_data_dir=<relative-name>` with `AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1`.
Our earlier `--app-data-dir` and environment-only probes did not exercise it.
Fresh-root negative control returned signed-out, while agy2/agy3 each used a
separate native token file. See [Antigravity report](ANTIGRAVITY.md). This is local
storage evidence; Two AIS OAuth identities now verified through native credential identity fields;
interactive onboarding and long-lived refresh remain pending.

The installed-AI inventory recognizes known CLI names on PATH and known macOS
app bundles in standard Applications folders. Five existing `agy2`–`agy6`
wrappers matched the exact file-backed pattern and had private token files.
Their directories were changed from 755 to 700 before linking. Native status
confirmed each account; AIS stores only the external app-data directory name.
`agy7` had no token file and was not linked. Other discovered AI clients are
inventory only until a separate adapter is verified.

## Comparable open-source projects inspected

- [agents-switcher](https://github.com/Jingyi-Jia/agents-switcher): distinguishes file-backed snapshots from isolation, and documents restrictions on switching while clients run. Its broader dashboard/automatic-selection scope is intentionally excluded here.
- [ccsw](https://github.com/newbdez33/ccsw): comparable multi-account Codex/Claude tool. Reviewed as prior art; no source code copied.

AIS chooses fresh native roots and process replacement over global token swapping.
Existing processes continue to address the exact same directory after selection,
re-login or logical removal. This avoids token-refresh races introduced by copying
old credentials back and forth. Two logins to the same upstream account may still
be affected by provider-side revocation rules; AIS cannot override those rules.

## Local verification method

1. Read `--version`, login help and CLI help from installed executables.
2. Run native login status in new private directories with credential overrides
   absent. Both Codex and Claude returned exit 1 / not signed in. No global login
   was imported automatically into those directories.
3. Use real official OAuth only with user participation; success requires both
   native login completion and a native status result indicating subscription OAuth.
4. Subprocess fixture tests prove AIS transport/state behavior, not upstream OAuth,
   access rights, identity differences between accounts, or actual token refresh.
5. Keep live refresh and other-OS runtime tests pending until actually observed.
