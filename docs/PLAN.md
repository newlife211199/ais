# AIS implementation plan

Goal: ship the local Go account manager with verified native CLI preservation.
Architecture and constraints: [DESIGN.md](DESIGN.md).

- [x] Storage: private directories, strict state schema, atomic replacement,
  kernel lock on Unix, validation. Tests first in internal/ais/store_test.go.
- [x] Adapters: native executable resolution, configuration snapshots, isolated
  environment, official login/status, macOS agy native directory adapter. Tests first in
  internal/ais/provider_test.go.
- [x] CLI: numbered menu, explicit provider/name forms, registry transactions,
  fresh roots for re-login, diagnostics, exec shims. Tests in app_test.go.
- [x] Integration: install/uninstall scripts for zsh/bash/POSIX PATH, native
  binaries untouched. Subprocess acceptance tests in tests/e2e.py.
- [x] Verification: go test -race -cover ./..., go vet ./..., lint, native status
  probes, cross-build macOS Intel/ARM64, Linux and Windows, measure size/startup.
- [x] Review and fix failures; README, research, security and acceptance reports.

Each implementation step follows a failing-test → implementation → passing-test
cycle. Work stays in the provided empty repository on codex/ais. No remote push,
cloud build or model inference is needed. OAuth evidence is never substituted by
fixtures. Antigravity isolation and live refresh are explicit acceptance gates.

## Live acceptance gates

- [x] Codex official OAuth completed with user participation; local native status confirms ChatGPT login.
- [ ] Claude live OAuth: blocked because the user currently has no eligible Claude account; no purchase or API-key substitution.
- [ ] Two distinct live accounts per provider running concurrently.
- [ ] Observe real native token refresh/expiry without credential tampering or billable model requests.
- [x] Native Antigravity sign-in observed (existing Google AI Pro session; no inference request).
- [x] Demonstrate empty-root native Antigravity directory isolation with correct flag.
- [x] Validate AIS Antigravity OAuth and two distinct native identity fields.
- [ ] Complete native interactive onboarding and observe refresh live.
- [ ] Linux and Windows runtime/security acceptance on those operating systems.

The current result is an RC, not completion of all original provider acceptance gates.

## Antigravity follow-up (2026-12-09)

- [x] Scan known AI CLIs on PATH and macOS app bundles in standard Applications folders.
- [x] Link existing file-backed `agy2`–`agy6` accounts without copying credentials; verify native status.
- [x] Package macOS Intel/ARM64 as one offline Universal archive with install/uninstall acceptance test.
- [ ] Observe interactive onboarding completion and long-term native refresh.

- [x] Inspect existing agy2/agy3 launchers and distinguish `--app_data_dir`
      from the invalid interactive `--app-data-dir` assumption.
- [x] Native empty-root test: correct flag gives signed-out; existing launchers
      use independent token files and file-storage logs.
- [x] Implement adapter with official ACP login, native interactive exec,
      private root, version and override guards.
- [x] Add fixture tests and document remaining live gates.
- [x] Complete Google OAuth for two AIS profiles; verify native status and identities.
- [ ] Complete interactive onboarding and observe native refresh live.
