BUILD_DIR ?= .build
BUILD_PATH := $(abspath $(BUILD_DIR))

.PHONY: build test vet verify docker-build docker-config \
	build-engine build-ui build-vault test-engine test-ui test-vault vet-engine vet-ui vet-vault

build: build-engine build-ui build-vault

test: test-engine test-ui test-vault

vet: vet-engine vet-ui vet-vault

verify: build test vet docker-config

build-engine:
	mkdir -p "$(BUILD_PATH)"
	cd genesis-engine && go build -trimpath -o "$(BUILD_PATH)/genesisd" ./cmd/genesisd

build-ui:
	mkdir -p "$(BUILD_PATH)"
	cd genesis-ui && go build -trimpath -o "$(BUILD_PATH)/genesis-ui" ./cmd/genesis-ui

build-vault:
	mkdir -p "$(BUILD_PATH)"
	cd genesis-vault && go build -trimpath -o "$(BUILD_PATH)/genesis-vault" ./cmd/genesis-vault

test-engine:
	cd genesis-engine && go test ./... -count=1

test-ui:
	cd genesis-ui && go test ./... -count=1 && node --check internal/server/web/app.js && node --check internal/server/web/taskgraph-history.js && node --test internal/server/web/taskgraph-history.test.mjs

test-vault:
	cd genesis-vault && go test ./... -count=1

vet-engine:
	cd genesis-engine && go vet ./...

vet-ui:
	cd genesis-ui && go vet ./...

vet-vault:
	cd genesis-vault && go vet ./...

docker-build:
	docker compose build

docker-config:
	docker compose config --quiet
