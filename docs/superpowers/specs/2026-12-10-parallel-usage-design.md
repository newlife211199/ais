# Parallel Usage Probing & In-Place ANSI Updates Design — 2026-12-10

## Goal

Eliminate sequential waiting and slow line-by-line streaming in `ais usage` by probing all Antigravity and Codex accounts concurrently and rendering a skeleton table upfront that updates in-place via ANSI on interactive TTYs.

## Concurrency Model (`internal/ais/usage.go`)

1. Collect `agyTargets := a.agyUsageTargets(ctx, st)` and `codexTargets := a.codexUsageTargets(ctx, st)` upfront (provider discovery, binary lookup, and version checks run once per provider).
2. Run all `agyTargets` and `codexTargets` probes concurrently in a bounded worker pool (`maxUsageConcurrency = 8`) using goroutines and a buffered completion channel.
3. Keep all state mutations and `a.out` writes on the single coordinator goroutine so `go test -race` remains completely race-free.
4. Preserve deterministic account ordering in the rendered output regardless of which probe finishes first.

## Interactive In-Place Rendering (`internal/ais/usage_view.go`, `terminal_unix.go`, `terminal_other.go`)

1. **Interactive vs Plain/Pipe/NO_COLOR:**
   - Enable live in-place ANSI updates only when `a.usageColorEnabled()` is true (Unix TTY, `TERM` set and not `dumb`, `NO_COLOR` unset).
   - When `a.usageColorEnabled()` is false (non-TTY pipes, `bytes.Buffer` tests, Windows, or `NO_COLOR=1`), run all probes in parallel and write the final complete table once without any `\x1b[` escapes.
2. **Terminal Viewport Safety (`terminalSize(out)`):**
   - Query `(rows, cols)` via `TIOCGWINSZ` on `darwin || linux` (fallback `(0, 0)` elsewhere).
   - Render `renderUsageDocument` immediately as a skeleton where unfinished accounts display `checking…` (dim). As each probe finishes, redraw in-place using `\r\x1b[<N>A\x1b[0J`.
   - If the terminal is narrower than 80 columns or its height is smaller than the rendered document (`rows > 0 && (lineCount >= rows || cols > 0 && cols < 80)`), render a compact 1-line-per-account live progress view (`checking…` / `done` / `unavailable`) that fits inside the viewport, then clear and print the full `renderUsageDocument` once all probes finish.

## Testing Strategy

- `internal/ais/usage_test.go`:
  - Verify parallel execution: e.g. 4 accounts each sleeping `250ms` complete in well under `800ms` (proving concurrency vs sequential `1000ms+`).
  - Verify skeleton/pending rendering (`checking…`) and deterministic output ordering.
- `tests/e2e.py`:
  - Verify `make test`, `make vet`, and `.tools/golangci-lint run ./...` pass, including `test_usage_colors_tty_and_respects_no_color` (`NO_COLOR=1` emits zero ANSI escapes on PTY).
