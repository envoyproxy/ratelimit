export GO111MODULE=on
PROJECT = ratelimit
REGISTRY ?= envoyproxy
IMAGE := $(REGISTRY)/$(PROJECT)
INTEGRATION_IMAGE := $(REGISTRY)/$(PROJECT)_integration
MODULE = github.com/envoyproxy/ratelimit
GIT_REF = $(shell git describe --tags --exact-match 2>/dev/null || git rev-parse --short=8 --verify HEAD)
VERSION ?= $(GIT_REF)
SHELL := /bin/bash
BUILDX_PLATFORMS := linux/amd64,linux/arm64/v8
# Root dir returns absolute path of current directory. It has a trailing "/".
PROJECT_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))
export PROJECT_DIR
ifneq ($(shell docker compose version 2>/dev/null),)
  DOCKER_COMPOSE=docker compose
else
  DOCKER_COMPOSE=docker-compose
endif

.PHONY: bootstrap
bootstrap: ;

# Server and CLI binaries used to stand up the counter store for the integration
# tests. tests_with_valkey overrides these so that the same suite runs against
# Valkey over the same Redis protocol. STORE_SERVER is exported because some
# integration tests start their own servers through test/common.WithMultiRedis,
# which reads it from the environment; without the export those tests would keep
# using redis-server during the Valkey run.
STORE_SERVER ?= redis-server
STORE_CLI ?= redis-cli
export STORE_SERVER

define REDIS_STUNNEL
cert = private.pem
pid = /var/run/stunnel.pid
[redis]
accept = 127.0.0.1:16381
connect = 127.0.0.1:6381
endef
define REDIS_PER_SECOND_STUNNEL
cert = private.pem
pid = /var/run/stunnel-2.pid
[redis]
accept = 127.0.0.1:16382
connect = 127.0.0.1:6382
endef
define REDIS_VERIFY_PEER_STUNNEL
cert = private.pem
pid = /var/run/stunnel-3.pid
[redis]
CAfile = cert.pem
accept = 127.0.0.1:16361
connect = 127.0.0.1:6361
endef
export REDIS_STUNNEL
export REDIS_PER_SECOND_STUNNEL
export REDIS_VERIFY_PEER_STUNNEL
redis.conf:
	echo "$$REDIS_STUNNEL" >> $@
redis-per-second.conf:
	echo "$$REDIS_PER_SECOND_STUNNEL" >> $@
redis-verify-peer.conf:
	echo "$$REDIS_VERIFY_PEER_STUNNEL" >> $@

.PHONY: bootstrap_redis_tls
bootstrap_redis_tls: redis.conf redis-per-second.conf redis-verify-peer.conf
	openssl req -new -newkey rsa:4096 -days 365 -nodes -x509 \
    -subj "/C=US/ST=Denial/L=Springfield/O=Dis/CN=localhost" \
    -addext "subjectAltName = DNS:localhost" \
    -keyout key.pem  -out cert.pem
	cat key.pem cert.pem > private.pem
	sudo cp cert.pem /usr/local/share/ca-certificates/redis-stunnel.crt
	chmod 640 key.pem cert.pem private.pem
	sudo update-ca-certificates
	sudo stunnel redis.conf
	sudo stunnel redis-per-second.conf
	sudo stunnel redis-verify-peer.conf
.PHONY: docs_format
docs_format:
	script/docs_check_format

.PHONY: fix_format
fix_format:
	script/docs_fix_format
	go fmt $(MODULE)/...

.PHONY: check_format
check_format: docs_format
	@gofmt -l $(shell go list -f '{{.Dir}}' ./...) | tee /dev/stderr | read && echo "Files failed gofmt" && exit 1 || true

.PHONY: compile
compile:
	mkdir -p ./bin
	go build -mod=readonly -o ./bin/ratelimit $(MODULE)/src/service_cmd
	go build -mod=readonly -o ./bin/ratelimit_client $(MODULE)/src/client_cmd
	go build -mod=readonly -o ./bin/ratelimit_config_check $(MODULE)/src/config_check_cmd

.PHONY: tests_unit
tests_unit: compile
	go test -race $(MODULE)/...

.PHONY: tests
tests: compile
	go test -race -tags=integration $(MODULE)/...

.PHONY: check_store_binaries
check_store_binaries:
	@command -v $(STORE_SERVER) >/dev/null 2>&1 || { echo "STORE_SERVER=$(STORE_SERVER) not found on PATH"; exit 1; }
	@command -v $(STORE_CLI) >/dev/null 2>&1 || { echo "STORE_CLI=$(STORE_CLI) not found on PATH"; exit 1; }
	@echo "store server: $$($(STORE_SERVER) --version)"
	@echo "store cli: $$($(STORE_CLI) --version)"

# Confirms the server listening on the given port self-reports as the store this
# invocation selected (STORE_SERVER), not whichever binary happened to be on PATH
# or already bound to the port. Valkey's INFO server reply carries server_name:valkey
# and valkey_version; Redis's does not.
.PHONY: check_store_identity
check_store_identity:
	@info=$$($(STORE_CLI) -p 6381 -a password123 --no-auth-warning INFO server); \
	is_valkey=$$(echo "$$info" | grep -c "^server_name:valkey"); \
	if [ "$(STORE_SERVER)" = "valkey-server" ]; then \
		if [ "$$is_valkey" -eq 0 ]; then \
			echo "expected Valkey on port 6381 but server did not report server_name:valkey"; \
			echo "$$info"; \
			exit 1; \
		fi; \
	else \
		if [ "$$is_valkey" -ne 0 ]; then \
			echo "expected Redis on port 6381 but server reported server_name:valkey"; \
			echo "$$info"; \
			exit 1; \
		fi; \
	fi; \
	echo "confirmed port 6381 is served by $(STORE_SERVER)"

# Stands up the counter store in every topology the service supports (single,
# sentinel, cluster, and stunnel-fronted TLS) and runs the integration suite
# against it. Parameterized over $(STORE_SERVER)/$(STORE_CLI) so that the Redis
# and Valkey runs share one recipe.
.PHONY: tests_with_store
tests_with_store: check_store_binaries bootstrap_redis_tls tests_unit
	$(STORE_SERVER) --port 6381 --requirepass password123 &
	$(STORE_SERVER) --port 6382 --requirepass password123 &
	$(STORE_SERVER) --port 6361 --requirepass password123 &

	$(STORE_SERVER) --port 6392 --requirepass password123 &
	$(STORE_SERVER) --port 6393 --requirepass password123 --slaveof 127.0.0.1 6392 --masterauth password123 &
	mkdir 26394 && cp test/integration/conf/sentinel.conf 26394/sentinel.conf && $(STORE_SERVER) 26394/sentinel.conf --sentinel --port 26394 &
	mkdir 26395 && cp test/integration/conf/sentinel.conf 26395/sentinel.conf && $(STORE_SERVER) 26395/sentinel.conf --sentinel --port 26395 &
	mkdir 26396 && cp test/integration/conf/sentinel.conf 26396/sentinel.conf && $(STORE_SERVER) 26396/sentinel.conf --sentinel --port 26396 &
	$(STORE_SERVER) --port 6397 --requirepass password123 &
	$(STORE_SERVER) --port 6398 --requirepass password123 --slaveof 127.0.0.1 6397 --masterauth password123 &
	mkdir 26399 && cp test/integration/conf/sentinel-pre-second.conf 26399/sentinel.conf && $(STORE_SERVER) 26399/sentinel.conf --sentinel --port 26399 &
	mkdir 26400 && cp test/integration/conf/sentinel-pre-second.conf 26400/sentinel.conf && $(STORE_SERVER) 26400/sentinel.conf --sentinel --port 26400 &
	mkdir 26401 && cp test/integration/conf/sentinel-pre-second.conf 26401/sentinel.conf && $(STORE_SERVER) 26401/sentinel.conf --sentinel --port 26401 &

	mkdir 6386 && cd 6386 && $(STORE_SERVER) --port 6386 --cluster-enabled yes --requirepass password123 &
	mkdir 6387 && cd 6387 && $(STORE_SERVER) --port 6387 --cluster-enabled yes --requirepass password123 &
	mkdir 6388 && cd 6388 && $(STORE_SERVER) --port 6388 --cluster-enabled yes --requirepass password123 &
	mkdir 6389 && cd 6389 && $(STORE_SERVER) --port 6389 --cluster-enabled yes --requirepass password123 &
	mkdir 6390 && cd 6390 && $(STORE_SERVER) --port 6390 --cluster-enabled yes --requirepass password123 &
	mkdir 6391 && cd 6391 && $(STORE_SERVER) --port 6391 --cluster-enabled yes --requirepass password123 &
	sleep 2
	echo "yes" | $(STORE_CLI) --cluster create -a password123 127.0.0.1:6386 127.0.0.1:6387 127.0.0.1:6388 --cluster-replicas 0
	echo "yes" | $(STORE_CLI) --cluster create -a password123 127.0.0.1:6389 127.0.0.1:6390 127.0.0.1:6391 --cluster-replicas 0
	$(STORE_CLI) --cluster check -a password123 127.0.0.1:6386
	$(STORE_CLI) --cluster check -a password123 127.0.0.1:6389

	$(MAKE) check_store_identity

	go test -race -tags=integration $(MODULE)/...

.PHONY: tests_with_redis
tests_with_redis: tests_with_store

# Runs the same suite as tests_with_redis against Valkey, which serves the same
# Redis protocol. Nothing in src/ changes between the two runs. Invoke this on its
# own rather than alongside tests_with_redis: both drive the shared tests_with_store
# recipe on fixed ports and directories, so one invocation can only serve one store.
.PHONY: tests_with_valkey
tests_with_valkey: STORE_SERVER = valkey-server
tests_with_valkey: STORE_CLI = valkey-cli
tests_with_valkey: tests_with_store

.PHONY: docker_tests
docker_tests:
	docker build -f Dockerfile.integration . -t $(INTEGRATION_IMAGE):$(VERSION) && \
	docker run $$(tty -s && echo "-it" || echo) $(INTEGRATION_IMAGE):$(VERSION)

# Same image as docker_tests, with the counter store swapped for Valkey. Run as a
# separate container because the recipe writes fixed ports and directories.
.PHONY: docker_tests_valkey
docker_tests_valkey:
	docker build -f Dockerfile.integration . -t $(INTEGRATION_IMAGE):$(VERSION) && \
	docker run $$(tty -s && echo "-it" || echo) $(INTEGRATION_IMAGE):$(VERSION) make tests_with_valkey

.PHONY: docker_image
docker_image: docker_tests
	docker build . -t $(IMAGE):$(VERSION)

.PHONY: docker_push
docker_push: docker_image
	docker push $(IMAGE):$(VERSION)

.PHONY: docker_multiarch_image
docker_multiarch_image: docker_tests
	docker buildx build -t $(IMAGE):$(VERSION) --platform $(BUILDX_PLATFORMS) .

.PHONY: docker_multiarch_push
docker_multiarch_push: docker_multiarch_image
	docker buildx build -t $(IMAGE):$(VERSION) --platform $(BUILDX_PLATFORMS) --push .

.PHONY: integration_tests
integration_tests:
	$(DOCKER_COMPOSE) --project-directory $(PWD)  -f integration-test/docker-compose-integration-test.yml up --build  --exit-code-from tester

.PHONY: precommit_install
precommit_install:
	python3 -m pip install -r requirements-dev.txt
	go install mvdan.cc/gofumpt@v0.1.1
	go install mvdan.cc/sh/v3/cmd/shfmt@latest
	go install golang.org/x/tools/cmd/goimports@v0.1.7
	pre-commit install
