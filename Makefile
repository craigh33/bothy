GOBIN ?= $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)
K8S_NAMESPACE ?= bothy
export DEV_CONFIG K8S_NAMESPACE

MOCKERY_VERSION := v3.9.2
MOCKERY := .local/tools/$(MOCKERY_VERSION)/mockery
LINT_FLAGS := --timeout=5m --build-tags=integration
DESKTOP_PACKAGES := ./cmd/bothy-desktop ./internal/desktop/... ./tools/desktop/...

.PHONY: help install install-cli dev-config setup delete-cluster disk-usage dev-prepare render build dev run test namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm

.PHONY: lint lint-full lint-examples generate-mocks coverage
.PHONY: desktop desktop-package desktop-cask desktop-test desktop-lint desktop-signing-check desktop-notarize

help:
	@echo 'make install, install-cli, setup, render, dev, run, build, disk-usage or delete-cluster'
	@echo 'make desktop, desktop-package, desktop-test or desktop-lint'
	@echo 'make desktop-signing-check, desktop-notarize or desktop-cask'
	@echo 'make generate-mocks, test, coverage, lint, lint-full or lint-examples'

install:
	brew bundle --file=configs/Brewfile
	$(MAKE) install-cli

install-cli:
	go build -o "$(GOBIN)/bothy" ./cmd

desktop desktop-package desktop-notarize desktop-cask: export VERSION ?= dev

desktop:
	go build -trimpath -ldflags "-X main.version=$$VERSION" -o dist/desktop/bothy ./cmd
	go build -trimpath -tags desktop,accessibility -ldflags "-X main.version=$$VERSION" -o dist/desktop/bothy-desktop ./cmd/bothy-desktop

desktop-package: desktop
	go run ./tools/desktop package

desktop-signing-check:
	go run ./tools/desktop signing-check

desktop-notarize:
	go run ./tools/desktop notarize

desktop-cask:
	go run ./tools/desktop cask

desktop-test: generate-mocks
	go vet -tags desktop $(DESKTOP_PACKAGES)
	go test -race -tags desktop $(DESKTOP_PACKAGES)
	go test -tags desktop,integration ./tests/integration -run '^TestDesktopSession'

desktop-lint: generate-mocks
	golangci-lint run --timeout=5m --build-tags=desktop,integration $(DESKTOP_PACKAGES) ./tests/integration

dev-config dev-prepare setup delete-cluster disk-usage render build dev run namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm:
	@go run ./tools/checkout $@

$(MOCKERY):
	GOBIN="$(abspath $(dir $@))" go install github.com/vektra/mockery/v3@$(MOCKERY_VERSION)

generate-mocks: $(MOCKERY)
	$(MOCKERY) --config .mockery.yml

coverage: generate-mocks
	go test -coverprofile=coverage.out ./internal/...
	go tool cover -func=coverage.out

test: generate-mocks
	go test ./...
	cd examples/function && go test ./...
	cd examples/linked/api && go test ./...

lint: generate-mocks
	golangci-lint config verify
	golangci-lint run $(LINT_FLAGS) --max-issues-per-linter=0 --max-same-issues=0 --uniq-by-line=false ./...

lint-full: lint

lint-examples:
	cd examples/function && golangci-lint run --timeout=5m ./...
	cd examples/welcome/api && golangci-lint run --timeout=5m ./...
	cd examples/linked/api && golangci-lint run --timeout=5m ./...
	cd examples/cgo && golangci-lint run --timeout=5m ./...
