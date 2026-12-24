DEV_CONFIG ?= dev.yaml
K8S_NAMESPACE ?= bothy
export DEV_CONFIG K8S_NAMESPACE

.PHONY: help install dev-config setup delete-cluster disk-usage dev-prepare render build dev run test namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm

help:
	@echo 'make install, setup, render, dev, run, build, disk-usage or delete-cluster'

install:
	brew bundle
	go install .

dev-config dev-prepare setup delete-cluster disk-usage render build dev run namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm:
	@go run . _make $@

test:
	go test ./...
	cd examples/function && go test ./...
