SHELL := /bin/bash

APP_NAMESPACE ?= integration-aggregator
RELEASE ?= integration-aggregator
OPENBAO_NAMESPACE ?= openbao
OPENBAO_RELEASE ?= openbao
MINIKUBE_PROFILE ?= integration-aggregator
KUBE_CONTEXT ?= $(MINIKUBE_PROFILE)
MINIKUBE_START_ARGS ?= --driver=docker --cpus=4 --memory=6000mb --disk-size=20g --wait=all --wait-timeout=5m
IMAGE ?= integration-aggregator
IMAGE_TAG ?= $(shell (find cmd internal -type f -name '*.go' -print | LC_ALL=C sort | xargs shasum -a 256; shasum -a 256 Dockerfile go.mod go.sum) | shasum -a 256 | cut -c1-12)
CHART_DIR := deploy/helm/integration-aggregator
CHART_CHECKSUM ?= $(shell find $(CHART_DIR) -type f -print | LC_ALL=C sort | xargs shasum -a 256 | shasum -a 256 | cut -c1-12)
TOKEN_SECRET := integration-aggregator-openbao
INTEGRATION_PORT ?= 18080
MOCK_OAUTH_PORT ?= 18081
PERF_PORT ?= 18082
PERF_DURATION ?= 20s
PERF_LEVELS ?= 1 5 10
PERF_REPORT ?= perf/REPORT.md
PERF_RESULTS_DIR ?=

.PHONY: build up down test integration-test perf-test

build:
	docker build -t $(IMAGE):$(IMAGE_TAG) .

up:
	@if ! minikube status --profile $(MINIKUBE_PROFILE) >/dev/null 2>&1; then minikube start --profile $(MINIKUBE_PROFILE) $(MINIKUBE_START_ARGS); fi
	minikube update-context --profile $(MINIKUBE_PROFILE)
	OPENBAO_NAMESPACE=$(OPENBAO_NAMESPACE) OPENBAO_RELEASE=$(OPENBAO_RELEASE) APP_NAMESPACE=$(APP_NAMESPACE) TOKEN_SECRET=$(TOKEN_SECRET) KUBE_CONTEXT=$(KUBE_CONTEXT) MINIKUBE_PROFILE=$(MINIKUBE_PROFILE) ci/provision-openbao.sh
	docker build -t $(IMAGE):$(IMAGE_TAG) .
	minikube image load --profile $(MINIKUBE_PROFILE) $(IMAGE):$(IMAGE_TAG)
	@set -e; \
	app_values_match() { \
		local current_values; \
		current_values="$$(helm get values $(RELEASE) --kube-context $(KUBE_CONTEXT) --namespace $(APP_NAMESPACE) --output json 2>/dev/null)" || return 1; \
		printf '%s' "$$current_values" | jq -e --arg image "$(IMAGE)" --arg tag "$(IMAGE_TAG)" --arg address "http://$(OPENBAO_RELEASE).$(OPENBAO_NAMESPACE).svc.cluster.local:8200" --arg secret "$(TOKEN_SECRET)" --arg chart "$(CHART_CHECKSUM)" '.image.repository == $$image and .image.tag == $$tag and .openBao.address == $$address and .openBao.tokenSecretName == $$secret and .deployment.templateChecksum == $$chart' >/dev/null; \
	}; \
	if app_values_match; then echo 'Application Helm values already match; skipping upgrade'; \
	else helm upgrade --install $(RELEASE) $(CHART_DIR) --kube-context $(KUBE_CONTEXT) --namespace $(APP_NAMESPACE) --set-string image.repository=$(IMAGE) --set-string image.tag=$(IMAGE_TAG) --set-string deployment.templateChecksum=$(CHART_CHECKSUM) --set-string openBao.address=http://$(OPENBAO_RELEASE).$(OPENBAO_NAMESPACE).svc.cluster.local:8200 --set-string openBao.tokenSecretName=$(TOKEN_SECRET) --wait --timeout 180s; fi
	kubectl --context $(KUBE_CONTEXT) rollout status deployment/$(RELEASE) --namespace $(APP_NAMESPACE) --timeout=180s

down:
	@if [[ "$(MINIKUBE_PROFILE)" != integration-aggregator && "$(MINIKUBE_PROFILE)" != integration-aggregator-* ]]; then \
		echo 'Refusing to delete a profile outside the reserved integration-aggregator* assignment profile family.' >&2; exit 1; \
	fi
	@if minikube profile list --output json 2>/dev/null | jq -e --arg profile "$(MINIKUBE_PROFILE)" '.valid[]? | select(.Name == $$profile)' >/dev/null; then \
		minikube delete --profile $(MINIKUBE_PROFILE); \
	else \
		echo 'Dedicated Minikube profile is already absent'; \
	fi

test:
	go test ./...

integration-test:
	@set -e; \
	$(MAKE) up; \
	app_pf=; mock_pf=; \
	cleanup() { if [[ -n "$$app_pf" ]]; then kill "$$app_pf" >/dev/null 2>&1 || true; wait "$$app_pf" >/dev/null 2>&1 || true; fi; if [[ -n "$$mock_pf" ]]; then kill "$$mock_pf" >/dev/null 2>&1 || true; wait "$$mock_pf" >/dev/null 2>&1 || true; fi; kubectl --context $(KUBE_CONTEXT) delete --namespace $(APP_NAMESPACE) -f deploy/test/mock-oauth2-server.yaml --ignore-not-found >/dev/null 2>&1 || true; }; \
	trap cleanup EXIT; \
	kubectl --context $(KUBE_CONTEXT) apply --namespace $(APP_NAMESPACE) -f deploy/test/mock-oauth2-server.yaml; \
	kubectl --context $(KUBE_CONTEXT) rollout status deployment/mock-oauth2-server --namespace $(APP_NAMESPACE) --timeout=120s; \
	kubectl --context $(KUBE_CONTEXT) port-forward --namespace $(APP_NAMESPACE) service/$(RELEASE) $(INTEGRATION_PORT):8080 >/dev/null 2>&1 & app_pf=$$!; \
	kubectl --context $(KUBE_CONTEXT) port-forward --namespace $(APP_NAMESPACE) service/mock-oauth2-server $(MOCK_OAUTH_PORT):8080 >/dev/null 2>&1 & mock_pf=$$!; \
	for attempt in $$(seq 1 30); do if curl -fsS http://127.0.0.1:$(INTEGRATION_PORT)/health >/dev/null 2>&1; then break; fi; sleep 1; done; \
	curl -fsS http://127.0.0.1:$(INTEGRATION_PORT)/health >/dev/null 2>&1; \
	curl -fsS http://127.0.0.1:$(MOCK_OAUTH_PORT)/isalive >/dev/null 2>&1; \
	INTEGRATION_BASE_URL=http://127.0.0.1:$(INTEGRATION_PORT) \
	MOCK_OIDC_BASE_URL=http://127.0.0.1:$(MOCK_OAUTH_PORT) \
	MOCK_OIDC_ISSUER_URL=http://mock-oauth2-server.$(APP_NAMESPACE).svc.cluster.local:8080/default \
	go test -count=1 -run '^TestIntegrationOAuthFlow$$' ./tests/integration

perf-test:
	@command -v k6 >/dev/null 2>&1 || { echo "k6 is required (macOS: brew install k6)" >&2; exit 1; }
	@set -e; \
	results="$(PERF_RESULTS_DIR)"; keep_results=0; \
	if [[ -z "$$results" ]]; then results="$$(mktemp -d)"; else mkdir -p "$$results"; keep_results=1; fi; \
	app_pf=; status=0; \
	cleanup() { if [[ -n "$$app_pf" ]]; then kill "$$app_pf" >/dev/null 2>&1 || true; wait "$$app_pf" >/dev/null 2>&1 || true; fi; if [[ "$$keep_results" != 1 ]]; then rm -rf "$$results"; fi; }; \
	trap cleanup EXIT; \
	kubectl --context $(KUBE_CONTEXT) port-forward --namespace $(APP_NAMESPACE) service/$(RELEASE) $(PERF_PORT):8080 >/dev/null 2>&1 & app_pf=$$!; \
	ready=0; for attempt in $$(seq 1 30); do if curl -fsS http://127.0.0.1:$(PERF_PORT)/health >/dev/null 2>&1; then ready=1; break; fi; sleep 1; done; \
	if [[ "$$ready" != 1 ]]; then echo "service port-forward did not become ready" >&2; exit 1; fi; \
	for vus in $(PERF_LEVELS); do \
	  if ! k6 run --vus "$$vus" --duration "$(PERF_DURATION)" \
	    -e BASE_URL=http://127.0.0.1:$(PERF_PORT) \
	    -e SUMMARY_PATH="$$results/summary-$$vus.json" \
	    -e PROVIDER=integration-test -e USER=test-user \
	    perf/token_retrieval.js; then status=1; fi; \
	done; \
	python3 perf/generate_report.py --results-dir "$$results" \
	  --levels "$(PERF_LEVELS)" --duration "$(PERF_DURATION)" --output "$(PERF_REPORT)"; \
	exit "$$status"
