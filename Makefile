SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

APP_NAME     := integration-aggregator
IMAGE_REPO   ?= ghcr.io/puttamanoj/integration-aggregator-takehome
IMAGE_TAG    ?= local
IMAGE        := $(IMAGE_REPO):$(IMAGE_TAG)

CLUSTER_NAME ?= minikube
NAMESPACE    := integration-aggregator
RELEASE_NAME := integration-aggregator
CHART_DIR    := deploy/helm

BAO_NAMESPACE           := openbao
BAO_RELEASE             := openbao
BAO_MOUNT               := oauthapp
BAO_DEV_TOKEN           ?= bao-local-dev-token
BAO_ADDR_IN_K8S         := http://$(BAO_RELEASE).$(BAO_NAMESPACE).svc.cluster.local:8200
OAUTH_REDIRECT          ?= http://127.0.0.1:8080/callback

OAUTHAPP_PLUGIN_VERSION ?= v2.1.0
OAUTHAPP_PLUGIN_NAME    := openbao-plugin-secrets-oauthapp
OAUTHAPP_PLUGIN_DIR     := /openbao/plugins

WORKER_COUNT ?= 4
QUEUE_SIZE   ?= 128

.PHONY: help test vet build docker-build cluster-up bao-up bao-plugin app-up up down status port-forward clean

help:
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

test: ## Run Go unit tests with race detector
	go test -race -v ./...

vet: ## Run Go vet and formatting check
	go vet ./...
	gofmt -s -w .
	@test -z "$$(gofmt -l .)" || (gofmt -d . && exit 1)

build: vet ## Build local server binary
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o bin/server ./cmd/server

docker-build: cluster-up ## Build image and load into minikube
	docker build -t $(IMAGE_REPO):$(IMAGE_TAG) .
	minikube image load $(IMAGE_REPO):$(IMAGE_TAG) -p $(CLUSTER_NAME)

cluster-up: ## Start minikube if not already running
	@if ! minikube status -p $(CLUSTER_NAME) --format='{{.Host}}' 2>/dev/null | grep -q Running; then \
		minikube start -p $(CLUSTER_NAME) --driver=docker; \
	fi
	@kubectl config use-context $(CLUSTER_NAME) > /dev/null

bao-up: cluster-up ## Install OpenBao in dev mode
	@kubectl get ns $(BAO_NAMESPACE) > /dev/null 2>&1 || kubectl create ns $(BAO_NAMESPACE)
	@helm repo list 2>/dev/null | grep -q '^openbao' || helm repo add openbao https://openbao.github.io/openbao-helm > /dev/null
	@helm repo update > /dev/null
	@helm upgrade --install $(BAO_RELEASE) openbao/openbao \
		--namespace $(BAO_NAMESPACE) \
		--create-namespace \
		--set "injector.enabled=false" \
		--set "server.dev.enabled=true" \
		--set "server.dev.devRootToken=$(BAO_DEV_TOKEN)" \
        --set "server.extraArgs=-dev-plugin-dir=$(OAUTHAPP_PLUGIN_DIR)" \
		--wait --timeout 5m
	@kubectl wait --for=condition=Ready pod/$(BAO_RELEASE)-0 -n $(BAO_NAMESPACE) --timeout=180s

bao-plugin: bao-up ## Idempotently install, register, and enable the oauthapp plugin
	@kubectl exec -n $(BAO_NAMESPACE) $(BAO_RELEASE)-0 -- sh -c ' \
		set -e; \
		export BAO_ADDR=http://127.0.0.1:8200; \
		export BAO_TOKEN=$(BAO_DEV_TOKEN); \
		if bao secrets list -format=json | grep -q "\"$(BAO_MOUNT)/\""; then \
			echo "oauthapp plugin already enabled at $(BAO_MOUNT)/"; \
			exit 0; \
		fi; \
		mkdir -p $(OAUTHAPP_PLUGIN_DIR); \
		if [ ! -f "$(OAUTHAPP_PLUGIN_DIR)/$(OAUTHAPP_PLUGIN_NAME)" ]; then \
			ARCH=$$(uname -m | sed "s/x86_64/amd64/;s/aarch64/arm64/"); \
			URL="https://github.com/openbao/openbao-plugin-secrets-oauthapp/releases/download/$(OAUTHAPP_PLUGIN_VERSION)/$(OAUTHAPP_PLUGIN_NAME)_linux_$${ARCH}.tar.gz"; \
			wget -qO- "$$URL" | tar -xz -C $(OAUTHAPP_PLUGIN_DIR); \
			chmod +x $(OAUTHAPP_PLUGIN_DIR)/$(OAUTHAPP_PLUGIN_NAME); \
		fi; \
		SHA256=$$(sha256sum $(OAUTHAPP_PLUGIN_DIR)/$(OAUTHAPP_PLUGIN_NAME) | awk "{print \$$1}"); \
		bao plugin register -sha256="$$SHA256" -command="$(OAUTHAPP_PLUGIN_NAME)" secret $(OAUTHAPP_PLUGIN_NAME); \
		bao secrets enable -path=$(BAO_MOUNT) $(OAUTHAPP_PLUGIN_NAME); \
	'

app-up: cluster-up ## Deploy integration-aggregator via Helm
	@kubectl get ns $(NAMESPACE) > /dev/null 2>&1 || kubectl create ns $(NAMESPACE)
	@kubectl create secret generic openbao-auth \
		--namespace $(NAMESPACE) \
		--from-literal=token=$(BAO_DEV_TOKEN) \
		--dry-run=client -o yaml | kubectl apply -f -
	@helm upgrade --install $(RELEASE_NAME) $(CHART_DIR) \
		--namespace $(NAMESPACE) \
		--set image.repository=$(IMAGE_REPO) \
		--set image.tag=$(IMAGE_TAG) \
		--set env.OPENBAO_ADDR=$(BAO_ADDR_IN_K8S) \
		--set env.OPENBAO_OAUTH_MOUNT=$(BAO_MOUNT) \
		--set env.OAUTH_REDIRECT_URL=$(OAUTH_REDIRECT) \
		--set env.WORKER_COUNT=$(WORKER_COUNT) \
		--set env.QUEUE_SIZE=$(QUEUE_SIZE) \
		--set existingSecretName=openbao-auth \
		--wait --timeout 5m

up: docker-build bao-up bao-plugin app-up ## Full local bring-up

status: ## Check pods and Helm releases
	@kubectl get pods -n $(BAO_NAMESPACE)
	@kubectl get pods -n $(NAMESPACE)
	@helm list -A

port-forward: ## Forward service port 8080 to localhost:8080
	kubectl port-forward -n $(NAMESPACE) svc/$(RELEASE_NAME) 8080:8080

down: ## Remove Helm releases and namespaces
	@helm uninstall $(RELEASE_NAME) -n $(NAMESPACE) 2>/dev/null || true
	@helm uninstall $(BAO_RELEASE) -n $(BAO_NAMESPACE) 2>/dev/null || true
	@kubectl delete ns $(NAMESPACE) --ignore-not-found --wait=false
	@kubectl delete ns $(BAO_NAMESPACE) --ignore-not-found --wait=false

clean: down ## Remove build artifacts
	rm -rf bin/