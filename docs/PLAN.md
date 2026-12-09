# AIS implementation plan

Goal: ship the local Go account manager with verified native CLI preservation.
Architecture and constraints: [DESIGN.md](DESIGN.md).

- [x] Storage: private directories, strict state schema, atomic replacement,
  kernel lock on Unix, validation. Tests first in internal/ais/store_test.go.
- [x] Adapters: native executable resolution, configuration snapshots, isolated
  environment, official login/status, safe unsupported agy. Tests first in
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
- [ ] Demonstrate safe Antigravity credential/refresh isolation before enabling its adapter.
- [ ] Linux and Windows runtime/security acceptance on those operating systems.

The current result is an RC, not completion of all original provider acceptance gates.

## Antigravity follow-up (2026-12-09)

- [x] Research official ACP login and upstream file/keyring regression reports.
- [x] Test six empty-root metadata variants and two native interactive launches.
- [x] Record failure to isolate native interactive 1.5.27 without changing HOME.
- [x] Add reproducible opt-in probe with secret-free structured output.
- [x] Guard native auth/status boundary; fail doctor for unsupported saved profiles;
      allow metadata-only unregister with credentials retained.
- [ ] Enable multi-account adapter only after the gates in ANTIGRAVITY.md pass.
