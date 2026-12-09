#!/bin/sh
# Merge unit and subprocess coverage from one fresh build, never stale metadata.
set -eu
cd "$(dirname "$0")/.."
mkdir -p test-results
run=$(mktemp -d "$PWD/test-results/coverage.XXXXXX")
mkdir -p "$run/unit" "$run/e2e" "$run/merged" "$run/bin"
go test -cover -coverpkg=./... ./internal/ais -args -test.gocoverdir="$run/unit"
go build -cover -coverpkg=./... -ldflags='-X ais/internal/ais.Version=0.1.0-rc1' -o "$run/bin/ais" ./cmd/ais
AIS_TEST_BINARY="$run/bin/ais" GOCOVERDIR="$run/e2e" python3 tests/e2e.py
go tool covdata merge -i="$run/unit,$run/e2e" -o="$run/merged"
go tool covdata textfmt -i="$run/merged" -o=test-results/coverage.out
go tool covdata percent -i="$run/merged"
