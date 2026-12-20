# Makefile

# Variables for file names.
TUP = tup.ebnf
HTML = tup.ebnf.html
FMT = tools/fmt_ebnf.go
FMT_HTML = tools/fmt_ebnf.html
FMT_JS = tools/fmt_ebnf.js

# Language server variables
LS_DIR = tools/tupls
LS_BIN = $(LS_DIR)/tupls
INSTALL_DIR = $(HOME)/bin

# VS Code extension variables
VSCODE_DIR = $(LS_DIR)/vscode
VSCODE_EXT_DIR = $(HOME)/.vscode/extensions/rowland.tuppence-language-server-0.0.1

# Cursor extension variables (same source, different install path)
CURSOR_EXT_DIR = $(HOME)/.cursor/extensions/rowland.tuppence-language-server-0.0.1

# Default target.
all: $(HTML)

# Generate tup.ebnf.html when tup.ebnf (or the Go formatter) is newer.
$(HTML): $(TUP) $(FMT) $(FMT_HTML) $(FMT_JS)
	@echo "Updating $(HTML) from $(TUP)..."
	go run $(FMT) -i $(TUP) -o $(HTML)

# Optional target to update the grammar explicitly.
grammar: $(HTML)

# Refresh the curated top-level parser golden outputs.
goldens:
	cd tup && UPDATE_TOP_LEVEL_GOLDENS=1 go test ./parse -run TestTopLevelGoldenFixtures

# Validate the curated top-level parser golden outputs without rewriting them.
test-goldens:
	cd tup && go test ./parse -run TestTopLevelGoldenFixtures

# Verify single- and multi-module semantic snapshots without rewriting them.
.PHONY: test-ir-goldens
test-ir-goldens:
	cd tup && go test ./ir -run '^TestIR(Multi)?Fixtures$$' -count=1

# Count call-resolution work with the embedded core, independent of wall time.
.PHONY: test-call-work
test-call-work:
	./tools/test-call-work.sh
	python3 tools/lookup-work.py
	python3 tools/check-work.py
	python3 tools/module-work.py
	python3 tools/construction-work.py

# Refresh the curated parser error golden outputs.
error-goldens:
	cd tup && UPDATE_ERROR_GOLDENS=1 go test ./parse -run TestErrorGoldenFixtures

# Validate the curated parser error golden outputs without rewriting them.
test-error-goldens:
	cd tup && go test ./parse -run TestErrorGoldenFixtures

# Build the language server
ls-build:
	@echo "Building language server..."
	cd $(LS_DIR) && go build -o tupls ./cmd/tupls

# Kill any running language server process so the new binary takes effect immediately
ls-kill:
	@pkill -x tupls && echo "Stopped running tupls process." || true

# Install the language server, stopping any running instance first
ls-install: ls-build ls-kill
	@echo "Installing language server to $(INSTALL_DIR)/..."
	mkdir -p $(INSTALL_DIR)
	cp $(LS_BIN) $(INSTALL_DIR)/

# Build the VS Code extension
vscode-build:
	@echo "Building VS Code extension..."
	cd $(VSCODE_DIR) && npm install && npm run compile

# Install the VS Code extension
vscode-install: ls-install vscode-build
	@echo "Installing VS Code extension..."
	rm -rf $(VSCODE_EXT_DIR)
	mkdir -p $(VSCODE_EXT_DIR)/bin
	cp $(LS_BIN) $(VSCODE_EXT_DIR)/bin/tupls
	cp -r $(VSCODE_DIR)/out $(VSCODE_EXT_DIR)/
	cp -r $(VSCODE_DIR)/node_modules $(VSCODE_EXT_DIR)/
	cp -r $(VSCODE_DIR)/syntaxes $(VSCODE_EXT_DIR)/
	cp -r $(VSCODE_DIR)/language-configuration.json $(VSCODE_EXT_DIR)/
	cp -r $(VSCODE_DIR)/package.json $(VSCODE_EXT_DIR)/
	cp -r $(VSCODE_DIR)/icons $(VSCODE_EXT_DIR)/

# Install the Cursor extension
cursor-install: ls-install vscode-build
	@echo "Installing Cursor extension..."
	rm -rf $(CURSOR_EXT_DIR)
	mkdir -p $(CURSOR_EXT_DIR)/bin
	cp $(LS_BIN) $(CURSOR_EXT_DIR)/bin/tupls
	cp -r $(VSCODE_DIR)/out $(CURSOR_EXT_DIR)/
	cp -r $(VSCODE_DIR)/node_modules $(CURSOR_EXT_DIR)/
	cp -r $(VSCODE_DIR)/syntaxes $(CURSOR_EXT_DIR)/
	cp -r $(VSCODE_DIR)/language-configuration.json $(CURSOR_EXT_DIR)/
	cp -r $(VSCODE_DIR)/package.json $(CURSOR_EXT_DIR)/
	cp -r $(VSCODE_DIR)/icons $(CURSOR_EXT_DIR)/

# Build and install everything for whichever editors are present
dev-setup: ls-install
	@installed=""; \
	if [ -d "$(HOME)/.vscode" ]; then \
		$(MAKE) vscode-install; \
		installed="$$installed VS Code"; \
	fi; \
	if [ -d "$(HOME)/.cursor" ]; then \
		$(MAKE) cursor-install; \
		installed="$$installed Cursor"; \
	fi; \
	if [ -z "$$installed" ]; then \
		echo "No supported editors detected (looked for ~/.vscode, ~/.cursor)."; \
	else \
		echo "Development environment setup complete for:$$installed."; \
		echo "Please restart any open editors to activate the extension."; \
	fi

# Clean up the generated files
clean: clean-ls clean-vscode
	rm -f $(HTML)

# Clean language server build artifacts
clean-ls:
	rm -f $(LS_BIN)

# Clean VS Code extension build artifacts
clean-vscode:
	rm -rf $(VSCODE_DIR)/out
	rm -rf $(VSCODE_DIR)/node_modules

test:
	cd tup && go test ./...

# One uncached pass per module, including all parser and IR goldens.
.PHONY: test-final
test-final:
	@set -e; for module in tup lib tools/tupls; do \
		(cd "$$module" && go test -count=1 ./... && go vet ./...); \
	done

.PHONY: all grammar goldens test-goldens error-goldens test-error-goldens clean clean-ls clean-vscode ls-build ls-kill ls-install vscode-build vscode-install cursor-install dev-setup test
