# AIS Desktop

Ultra-lightweight desktop companion for **AIS (AI Switch)** built with [Wails v3](https://v3.wails.io/), Vanilla TypeScript, CSS, and Vite, sharing the `ais/core` Go package directly with the CLI.

## Documentation

- [Installation & Usage Guide](../docs/DESKTOP_GUIDE.md)
- [Architecture](../docs/DESKTOP_ARCHITECTURE.md)
- [Build & Packaging](../docs/DESKTOP_BUILD.md)
- [Security](../docs/DESKTOP_SECURITY.md)

## Quick Commands

Run from the repository root:

```sh
cd desktop/frontend && npm ci && cd ../..
make desktop-test
make desktop-build
make desktop-package
```
