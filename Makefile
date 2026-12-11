.PHONY: build test vet lint release package package-check clean coverage desktop-build desktop-test desktop-package
VERSION ?= 0.1.0-rc10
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
desktop-build:
	AIS_VERSION=$(VERSION) sh scripts/build-desktop.sh
desktop-test:
	cd desktop && go vet ./... && go test -race ./... && (cd frontend && npx tsc --noEmit)
desktop-package:
	AIS_VERSION=$(VERSION) sh scripts/package-desktop.sh
clean:
	rm -rf dist coverage.out test-results desktop/bin desktop/frontend/dist

coverage:
	sh scripts/coverage.sh
