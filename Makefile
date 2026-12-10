.PHONY: build test vet lint release package package-check clean coverage
VERSION ?= 0.1.0-rc8
build:
	go build -trimpath -ldflags='-s -w -X ais/internal/ais.Version=$(VERSION)' -o dist/ais ./cmd/ais
test: build
	go test -race -coverprofile=coverage.out ./...
	python3 tests/e2e.py
	python3 tests/test_agy_probe.py
vet:
	go vet ./...
lint:
	.tools/golangci-lint run ./...
release:
	AIS_VERSION=$(VERSION) sh scripts/build.sh
package: release
	AIS_VERSION=$(VERSION) sh scripts/package.sh
package-check: package
	python3 tests/test_package.py
clean:
	rm -rf dist coverage.out test-results

coverage:
	sh scripts/coverage.sh
