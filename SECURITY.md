# Security Policy

## Reporting a Vulnerability

Please do **not** open a public GitHub issue for security vulnerabilities.

If you discover a security issue in AIS (CLI, `core`, or Desktop), please report it privately via GitHub Security Advisories on [newlife211199/ais](https://github.com/newlife211199/ais/security/advisories/new) or contact the maintainers directly.

When reporting an issue, please include:

- A clear description of the vulnerability and potential impact
- Minimal reproduction steps
- AIS version (`ais --version`), OS/architecture, and relevant native CLI versions
- Redacted `ais doctor` output if applicable

> **Important:** Never attach `~/.ais` state directories, `auth.json`, `.credentials.json`, `.claude.json`, API keys, or OAuth callback URLs/codes to any report or issue.

## Security Architecture & Boundaries

For details on AIS's isolation model, implemented filesystem/locking controls, and known limits, see:

- [CLI & Core Security Boundaries](docs/SECURITY.md)
- [Desktop Security Architecture](docs/DESKTOP_SECURITY.md)
