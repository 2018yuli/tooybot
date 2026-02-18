SHELL := /usr/bin/env bash

ROOT_DIR := $(abspath .)
BIN_DIR := $(ROOT_DIR)/bin
RUST_TARGET_DIR := $(BIN_DIR)/rust-target
RELEASE_DIR := $(BIN_DIR)/release
RELEASE_BIN_DIR := $(RELEASE_DIR)/bin
RELEASE_ARCHIVE := $(BIN_DIR)/toybot-release.tar.gz
TOYBOT_HOME ?= $(HOME)/.toybot
HOME_RELEASE_DIR := $(BIN_DIR)/release-home
HOME_RELEASE_ARCHIVE := $(BIN_DIR)/toybot-home.tar.gz
ENV_EXAMPLE_SRC ?= $(ROOT_DIR)/docs/.env
ENV_EXAMPLE_NAME := .env_example
ENV_EXAMPLE_OUT := $(BIN_DIR)/$(ENV_EXAMPLE_NAME)

GO_BACKEND_OUT := $(BIN_DIR)/toybot
GO_WATCHER_OUT := $(BIN_DIR)/watch_stone_skill
RUST_CLI_OUT := $(BIN_DIR)/cli
RUST_STONE_OUT := $(BIN_DIR)/stone

.PHONY: build-go build-rust build package package-home release clean

build-go:
	mkdir -p "$(BIN_DIR)"
	cd backend && go build -o ../bin/toybot ./cmd/toybot
	go build -o "$(GO_WATCHER_OUT)" ./workspace/watch_stone_skill.go

build-rust:
	mkdir -p "$(BIN_DIR)"
	cd lang && CARGO_TARGET_DIR=../bin/rust-target cargo build --release -p toylang --bin cli --bin stone
	cp "$(RUST_TARGET_DIR)/release/cli" "$(RUST_CLI_OUT)"
	cp "$(RUST_TARGET_DIR)/release/stone" "$(RUST_STONE_OUT)"

build: build-go build-rust
	if [ -f "$(ENV_EXAMPLE_SRC)" ]; then cp "$(ENV_EXAMPLE_SRC)" "$(ENV_EXAMPLE_OUT)"; fi

package: build
	rm -rf "$(RELEASE_DIR)"
	mkdir -p "$(RELEASE_BIN_DIR)"
	cp "$(GO_BACKEND_OUT)" "$(GO_WATCHER_OUT)" "$(RUST_CLI_OUT)" "$(RUST_STONE_OUT)" "$(RELEASE_BIN_DIR)/"
	if [ -f "$(ENV_EXAMPLE_SRC)" ]; then cp "$(ENV_EXAMPLE_SRC)" "$(RELEASE_BIN_DIR)/$(ENV_EXAMPLE_NAME)"; fi
	cp -R workspace "$(RELEASE_DIR)/workspace"
	cp README.md "$(RELEASE_DIR)/README.md"
	"$(RELEASE_BIN_DIR)/watch_stone_skill" \
		--scripts-dir "$(RELEASE_DIR)/workspace/scripts" \
		--template "$(RELEASE_DIR)/workspace/stone_skill.md" \
		--output "$(RELEASE_DIR)/workspace/stone_skill.md" \
		--output "$(RELEASE_DIR)/workspace/skills/stone-cli-scripts/SKILL.md" \
		--repo-root "$(RELEASE_DIR)"
	printf '%s\n' '{' '  "agents": {' '    "defaults": {' '      "workspace": "./workspace"' '    }' '  }' '}' > "$(RELEASE_DIR)/config.json"
	printf '%s\n' '#!/usr/bin/env bash' 'set -euo pipefail' 'ROOT="$$(cd "$$(dirname "$${BASH_SOURCE[0]}")" && pwd)"' 'export TOYBOT_HOME="$$ROOT"' 'cd "$$ROOT"' 'exec "$$ROOT/bin/toybot" "$$@"' > "$(RELEASE_DIR)/run-toybot.sh"
	chmod +x "$(RELEASE_DIR)/run-toybot.sh"
	tar -czf "$(RELEASE_ARCHIVE)" -C "$(BIN_DIR)" release
	@echo "Release package ready:"
	@echo "  - $(RELEASE_DIR)"
	@echo "  - $(RELEASE_ARCHIVE)"

package-home: build
	if [ ! -d "$(TOYBOT_HOME)" ]; then echo "TOYBOT_HOME not found: $(TOYBOT_HOME)"; exit 1; fi
	rm -rf "$(HOME_RELEASE_DIR)"
	mkdir -p "$(HOME_RELEASE_DIR)"
	cp -a "$(TOYBOT_HOME)/." "$(HOME_RELEASE_DIR)/"
	rm -rf "$(HOME_RELEASE_DIR)/workspace"
	cp -a "$(ROOT_DIR)/workspace" "$(HOME_RELEASE_DIR)/workspace"
	mkdir -p "$(HOME_RELEASE_DIR)/bin"
	cp "$(GO_BACKEND_OUT)" "$(GO_WATCHER_OUT)" "$(RUST_CLI_OUT)" "$(RUST_STONE_OUT)" "$(HOME_RELEASE_DIR)/bin/"
	if [ -f "$(ENV_EXAMPLE_SRC)" ]; then cp "$(ENV_EXAMPLE_SRC)" "$(HOME_RELEASE_DIR)/bin/$(ENV_EXAMPLE_NAME)"; fi
	"$(HOME_RELEASE_DIR)/bin/watch_stone_skill" \
		--scripts-dir "$(HOME_RELEASE_DIR)/workspace/scripts" \
		--template "$(HOME_RELEASE_DIR)/workspace/stone_skill.md" \
		--output "$(HOME_RELEASE_DIR)/workspace/stone_skill.md" \
		--output "$(HOME_RELEASE_DIR)/workspace/skills/stone-cli-scripts/SKILL.md" \
		--repo-root "$(HOME_RELEASE_DIR)"
	tar -czf "$(HOME_RELEASE_ARCHIVE)" -C "$(HOME_RELEASE_DIR)" .
	@echo "Home package ready:"
	@echo "  - $(HOME_RELEASE_ARCHIVE)"
	@echo "Usage:"
	@echo "  mkdir -p ~/.toybot && tar -xzf $(HOME_RELEASE_ARCHIVE) -C ~/.toybot"
	@echo "  ~/.toybot/bin/toybot status"

release: package

clean:
	rm -rf "$(BIN_DIR)/rust-target" "$(GO_BACKEND_OUT)" "$(GO_WATCHER_OUT)" "$(RUST_CLI_OUT)" "$(RUST_STONE_OUT)" "$(ENV_EXAMPLE_OUT)" "$(RELEASE_DIR)" "$(RELEASE_ARCHIVE)" "$(HOME_RELEASE_DIR)" "$(HOME_RELEASE_ARCHIVE)"
