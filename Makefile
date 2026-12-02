BINARY_NAME := agy-watch
BIN_DIR     := $(CURDIR)/bin
DAEMON_DIR  := $(CURDIR)/daemon
INSTALL_BIN ?= $(HOME)/.local/bin/$(BINARY_NAME)

.PHONY: all build-daemon test install-hooks install-bin pair serve clean

all: build-daemon

build-daemon:
	@mkdir -p $(BIN_DIR)
	cd $(DAEMON_DIR) && go build -trimpath -o $(BIN_DIR)/$(BINARY_NAME) ./cmd/agy-watch
	@echo "Built $(BIN_DIR)/$(BINARY_NAME)"

test:
	cd $(DAEMON_DIR) && go test -v -race ./...

install-bin: build-daemon
	@mkdir -p $(dir $(INSTALL_BIN))
	install -m 0755 $(BIN_DIR)/$(BINARY_NAME) $(INSTALL_BIN)
	@echo "Installed $(INSTALL_BIN)"

install-hooks: build-daemon
	$(BIN_DIR)/$(BINARY_NAME) install-hooks

pair: build-daemon
	$(BIN_DIR)/$(BINARY_NAME) pair

serve: build-daemon
	$(BIN_DIR)/$(BINARY_NAME) serve

clean:
	rm -rf $(BIN_DIR)
