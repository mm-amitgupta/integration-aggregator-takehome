# make up   : minikube + OpenBao (oauthapp plugin) + the service. Idempotent.
# make down : tear everything down.
SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c
.DEFAULT_GOAL := help

PROFILE        ?= aggregator
MINIKUBE_ARGS  ?= --cpus=2 --memory=4096
KUBECTL        := kubectl --context $(PROFILE)
HELM           := helm --kube-context $(PROFILE)

SECRETS_DIR    := .secrets
ROOT_TOKEN     := $(SECRETS_DIR)/bao-root-token

OPENBAO_CHART_VERSION ?=
PLUGIN_REF     ?= main
BAO_IMAGE_REPO := local/openbao-oauthapp
BAO_IMAGE_TAG  := dev

APP_CHART      ?= ./deploy/chart/integration-aggregator
APP_CHART_VERSION ?=
APP_IMAGE_REPO ?= local/integration-aggregator
APP_IMAGE_TAG  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
BUILD_APP      ?= 1
REDIRECT_URL   ?= http://localhost:8080/callback

export KUBE_CONTEXT := $(PROFILE)
export ROOT_TOKEN_FILE := $(ROOT_TOKEN)

.PHONY: help up down cluster root-token openbao-image openbao configure app-image app \
	    mock-oidc e2e smoke perf forward test

help:
	@grep -E '^[a-z0-9-]+:.*?## ' $(MAKEFILE_LIST) | awk -F':.*?## ' '{printf "  %-12s %s\n", $$1, $$2}'

up: cluster root-token openbao-image openbao configure app-image app ## Bring everything up (idempotent)
	@echo "==> up: done. Run 'make forward' to reach the API on http://localhost:8080"

cluster:
	@minikube status -p $(PROFILE) >/dev/null 2>&1 \
	  && echo "==> minikube '$(PROFILE)' already running" \
	  || minikube start -p $(PROFILE) $(MINIKUBE_ARGS)

root-token:
	@mkdir -p $(SECRETS_DIR) && chmod 700 $(SECRETS_DIR)
	@[ -s $(ROOT_TOKEN) ] || (head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' > $(ROOT_TOKEN))
	@chmod 600 $(ROOT_TOKEN)

openbao-image:
	@echo "==> building OpenBao + oauthapp image inside minikube"
	@minikube -p $(PROFILE) image build -t $(BAO_IMAGE_REPO):$(BAO_IMAGE_TAG) \
	  deploy/openbao
	@minikube -p $(PROFILE) image ls | grep -q "$(BAO_IMAGE_REPO)" || (echo "ERROR: OpenBao image was not built" >&2; exit 1)

openbao:
	@echo "==> installing OpenBao (dev mode)"
	@helm repo add openbao https://openbao.github.io/openbao-helm --force-update >/dev/null
	@$(HELM) upgrade --install openbao openbao/openbao -n openbao --create-namespace \
	  $(if $(OPENBAO_CHART_VERSION),--version $(OPENBAO_CHART_VERSION)) \
	  -f deploy/openbao/values.yaml \
	  --set server.image.repository=$(BAO_IMAGE_REPO) --set server.image.tag=$(BAO_IMAGE_TAG) \
	  --set-file server.dev.devRootToken=$(ROOT_TOKEN) --wait --timeout 5m >/dev/null
	@$(KUBECTL) -n openbao wait --for=condition=Ready pod/openbao-0 --timeout=180s

configure:
	@./scripts/configure-openbao.sh

app-image:
ifeq ($(BUILD_APP),1)
	@echo "==> building service image $(APP_IMAGE_REPO):$(APP_IMAGE_TAG) inside minikube"
	@minikube -p $(PROFILE) image build -t $(APP_IMAGE_REPO):$(APP_IMAGE_TAG) .
else
	@echo "==> using published image $(APP_IMAGE_REPO):$(APP_IMAGE_TAG)"
endif

app:
	@echo "==> deploying service from chart $(APP_CHART)"
	@$(HELM) upgrade --install aggregator $(APP_CHART) -n aggregator --create-namespace \
	  $(if $(APP_CHART_VERSION),--version $(APP_CHART_VERSION)) \
	  --set fullnameOverride=aggregator \
	  --set image.repository=$(APP_IMAGE_REPO) --set image.tag=$(APP_IMAGE_TAG) \
	  --set image.pullPolicy=$(if $(filter 1,$(BUILD_APP)),Never,IfNotPresent) \
	  --set app.redirectUrl=$(REDIRECT_URL) --wait --timeout 3m >/dev/null
	@$(KUBECTL) -n aggregator rollout status deploy/aggregator --timeout=120s

down: ## Tear everything down (deletes the minikube profile)
	-@$(HELM) uninstall aggregator -n aggregator 2>/dev/null
	-@$(HELM) uninstall openbao -n openbao 2>/dev/null
	-@minikube delete -p $(PROFILE)
	@rm -rf $(SECRETS_DIR)

mock-oidc: ## Deploy the local OIDC provider used by the smoke test
	@$(KUBECTL) apply -f deploy/mock-oidc/mock-oidc.yaml >/dev/null
	@$(KUBECTL) -n mock-oidc rollout status deploy/mock-oidc --timeout=180s

e2e: mock-oidc ## Smoke test + perf test (port-forwards handled for you)
	@./scripts/e2e.sh

smoke: mock-oidc ## Smoke test only
	@SKIP_PERF=1 ./scripts/e2e.sh

forward: ## Port-forward the API to http://localhost:8080
	$(KUBECTL) -n aggregator port-forward svc/aggregator 8080:80

test: ## Unit tests
	python -m pytest -q
