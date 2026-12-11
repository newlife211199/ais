# AIS Desktop UI/UX Specification

## Philosophy

**Ultra Lightweight — Fast — Minimal — Local First — Developer First.**

- No sidebar, no multi-level navigation, no dashboard cards, no charts, no gradients, no glassmorphism/blur, no continuous animations.
- Single WebView using semantic HTML, pure CSS variables, system font stack, tabular numbers (`font-variant-numeric: tabular-nums`), and inline SVG icons.

## Display Modes

### Compact Mode (420 × 480 logical px, resizable, min 340 × 360)
- **Titlebar (34px)**: Native macOS traffic lights (`MacTitleBarHiddenInset`) / frameless controls on Windows & Linux, centered `AIS`, Always-on-Top pin toggle, Collapse to Mini button.
- **Header**: `Accounts` title + local profile count, Search toggle (`/` or `⌘F`), Refresh all (`⌘R`), `+ Add` button.
- **Provider Tabs**: `Antigravity (N)`, `Codex (N)`, `Claude (N)`, `Other`.
- **Model Selector**: Flat dropdown for providers with model/limit groups (e.g. `Gemini`, `Claude / GPT`).
- **Scrollable List**: Sticky `PROFILE | 5H LEFT | WEEK LEFT` header; only the account list scrolls. Each `31px` row displays status dot, profile name, 5h & Week progress bars (`5px` height) with tabular percentages, and `✓` (active) or `›` (expand details).
  - Clicking an inactive profile performs a 1-click Quick Switch (no confirmation modal).
  - Clicking `›` expands inline Account Details (email, account kind, data directory, duplicate-identity badge, all model groups & reset times, single-account Refresh, Re-login, Rename, Remove).
- **Sticky Footer**: Last updated / stale status dot & timestamp on left; `Manage` and Settings (`⚙`) on right.

### Mini Mode (300 × 195 logical px, resizable, min 260 × 150)
- **Titlebar (30px)**: Refresh, Always-on-Top pin, Expand to Compact (`⌘M`).
- **Provider Cards**: Active account per selected provider (`ANTIGRAVITY`, `CODEX`, `CLAUDE CODE`), model label, quota bars, and `Switch ⌄` inline dropdown for 1-click switching without leaving Mini Mode.

## Design Tokens

| Token | Dark Mode | Light Mode |
|---|---|---|
| Background | `#191B20` | `#F7F8FA` |
| Surface | `#24272E` | `#FFFFFF` |
| Hover Surface | `#2C3038` | `#F0F2F5` |
| Border | `#383D44` | `#DCE0E6` |
| Primary Text | `#E2E5EA` | `#252B36` |
| Secondary Text | `#9299A6` | `#77808D` |
| Success (`>= 50%`) | `#65B68D` | `#32845B` |
| Warning (`20%–49.9%`) | `#C6AA5D` | `#9F781C` |
| Critical (`< 20%`) | `#C96B6B` | `#C64D4D` |

Colors are never the sole indicator: percentages, `—` for missing/unsupported data, and text labels (`stale`, error reason) always accompany color.

## Verified Screenshots (Live App)

- [compact-dark.png](screenshots/compact-dark.png)
- [mini-dark.png](screenshots/mini-dark.png)
- [compact-light.png](screenshots/compact-light.png)
- [mini-light.png](screenshots/mini-light.png)
