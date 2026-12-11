PYTHON ?= .venv/bin/python
DEV_CONFIG ?= dev.yaml
K8S_NAMESPACE ?= bothy
RUN := bash scripts/with_cluster.sh
export PYTHON DEV_CONFIG K8S_NAMESPACE

.PHONY: help install python-deps dev-config setup delete-cluster disk-usage dev-prepare render build dev run test namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm

help:
	@echo 'make python-deps, setup, render, dev, run, build, disk-usage or delete-cluster'

install:
	brew bundle
	$(MAKE) python-deps

python-deps:
	python3 -m venv .venv
	$(PYTHON) -m pip install -r requirements.txt

dev-config dev-prepare setup render build dev run namespace sealed-secrets secrets inotify postgres databases restore seed api-keys valkey unleash ministack aws-services lambdas lgtm:
	@$(RUN) bash scripts/bothy.sh $@

delete-cluster:
	$(RUN) bash scripts/cluster_lifecycle.sh delete

disk-usage:
	$(RUN) $(PYTHON) scripts/disk_usage.py

test:
	$(PYTHON) -m unittest discover -s tests
