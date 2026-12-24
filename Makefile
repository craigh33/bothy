GOBIN ?= $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)
K8S_NAMESPACE ?= bothy
export DEV_CONFIG K8S_NAMESPACE

.PHONY: help install install-cli dev-config setup delete-cluster disk-usage dev-prepare render build dev run test namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm

help:
	@echo 'make install, install-cli, setup, render, dev, run, build, disk-usage or delete-cluster'

install:
	brew bundle --file=configs/Brewfile
	$(MAKE) install-cli

install-cli:
	go build -o "$(GOBIN)/bothy" ./cmd

dev-config dev-prepare setup delete-cluster disk-usage render build dev run namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm:
	@go run ./tools/checkout $@

test:
	go test ./...
	cd examples/function && go test ./...
