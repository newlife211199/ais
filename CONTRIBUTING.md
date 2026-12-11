# Contributing to AIS

Thank you for your interest in contributing to **AIS (AI Switch)**!

## Getting Started

### Prerequisites

- **Go** >= 1.25
- **Python 3** (for CLI E2E and package verification tests)
- **Node.js** >= 20 & npm (for `desktop/frontend` TypeScript checks and Vite builds)
- **Wails v3 CLI** (optional, only needed for full Wails desktop packaging/dev mode)

### Repository Layout

- `cmd/ais/`: CLI entry point
- `core/`: Shared Go package (zero external dependencies) containing account registry, atomic state store, advisory locks, provider adapters (`codex`, `claude`, `agy`), discovery/linking, parallel quota probing, `.aisrc` pinning, and config sync
- `internal/ais/`: CLI commands, terminal menu, shims, and shell completion
- `desktop/`: AIS Desktop app built with Wails v3 + Vanilla TypeScript + Vite
- `scripts/`: Build, install, uninstall, coverage, and packaging scripts
- `tests/`: Python E2E acceptance tests (`tests/e2e.py`, `tests/test_agy_probe.py`, `tests/test_package.py`)
- `docs/`: Architecture, security, acceptance, and desktop documentation

## Development & Testing

Run the full verification suite before submitting a pull request:

```sh
# CLI & Core
make vet
make test

# Desktop (Go vet, race tests, and frontend TypeScript check)
make desktop-test
```

Optional linter (if installed via `GOBIN="$PWD/.tools" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.7.2`):

```sh
make lint
```

## Security & Privacy Rules

AIS handles isolated authentication roots and local AI CLI orchestration. Every contribution must uphold these invariants:

1. **Zero token parsing or logging**: Never read, print, log, or transmit provider credentials/tokens.
2. **Fail closed**: Never silently discard corrupt `state.json`, bypass symlink checks, or relax `0700`/`0600` file permissions.
3. **Zero network client in `core/`**: Quota checks and authentication must delegate strictly to official native CLIs (`codex`, `claude`, `agy`).
4. **Preserve native boundaries**: Never replace original CLI binaries or overwrite native user configs.

See [SECURITY.md](SECURITY.md) and [docs/SECURITY.md](docs/SECURITY.md) for full details.

## Submitting a Pull Request

1. Fork the repository and create a branch from `main`.
2. Keep changes focused and add unit/E2E tests for new behavior.
3. Verify `make vet`, `make test`, and `make desktop-test` all pass.
4. Open a Pull Request describing the motivation, changes, and test results.
