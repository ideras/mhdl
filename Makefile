# Builds, tests and installs Mini-HDL: the mhdl tool, the reference MIPS
# disassembler mips-disasm, and the std folder of reference chips.
# `make help` lists the targets.

GO      ?= go
PREFIX  ?= /usr/local
BUILD   := build

# The version mhdl prints: the latest tag and the commits since it, or the
# commit alone while the repository has no tag.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
GOBUILD := $(GO) -C src build -trimpath -ldflags '-X main.version=$(VERSION)'

.PHONY: all build test test-vscode examples check golden install uninstall vsix dist dist-linux dist-windows dist-macos clean help

all: build

# mhdl finds the std folder next to itself, so build/std links to std/: an
# edit to a std file needs no rebuild. Go's build cache keeps a rebuild fast.
build: $(BUILD)/std
	$(GOBUILD) -o $(CURDIR)/$(BUILD)/ ./cmd/mhdl ./cmd/mips-disasm

$(BUILD)/std:
	@mkdir -p $(BUILD)
	ln -sfn ../std $@

# install uses the programs that are there, so `sudo make install` after
# `make` builds nothing as root.
$(BUILD)/mhdl $(BUILD)/mips-disasm:
	@$(MAKE) --no-print-directory build

test:
	$(GO) -C src vet ./...
	@files=$$(gofmt -l src); if [ -n "$$files" ]; then echo "gofmt would change:"; echo "$$files"; exit 1; fi
	$(GO) -C src test -count=1 ./...

examples: build
	MHDL=$(BUILD)/mhdl DISASM=$(BUILD)/mips-disasm examples/run_examples.sh

# The tests of the VS Code extension run its checks with build/mhdl. They
# need Node.js; without it, check skips them.
test-vscode: build
	node --test vscode-extension/mhdl-vscode/test/*.test.js

check: test examples
	@if command -v node >/dev/null; then $(MAKE) --no-print-directory test-vscode; else echo "SKIP  the VS Code extension's tests (Node.js is not installed)"; fi

# Rewrites examples/checks/*.golden after a deliberate change to a message.
golden:
	$(GO) -C src test ./cmd/mhdl -run TestGolden -update

# PREFIX/bin/mhdl finds PREFIX/share/mhdl/std.
install: $(BUILD)/mhdl $(BUILD)/mips-disasm
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 $(BUILD)/mhdl $(BUILD)/mips-disasm $(DESTDIR)$(PREFIX)/bin/
	rm -rf $(DESTDIR)$(PREFIX)/share/mhdl/std
	install -d $(DESTDIR)$(PREFIX)/share/mhdl/std
	install -m 644 std/*.hdl $(DESTDIR)$(PREFIX)/share/mhdl/std/

uninstall:
	rm -f $(DESTDIR)$(PREFIX)/bin/mhdl $(DESTDIR)$(PREFIX)/bin/mips-disasm
	rm -rf $(DESTDIR)$(PREFIX)/share/mhdl

# Packages the VS Code extension as build/mhdl-VERSION.vsix (needs Node.js).
vsix: test-vscode
	@mkdir -p $(BUILD)
	cd vscode-extension/mhdl-vscode && npx --yes @vscode/vsce package --skip-license --out $(CURDIR)/$(BUILD)/ < /dev/null

# Release archives in build/dist, as the release workflow makes them: mhdl
# and mips-disasm, with the std folder next to them, LICENSE and INSTALL.md.
# Linux and Windows x64 build anywhere; the universal macOS binary needs
# lipo and codesign, so dist makes it only on a Mac.
DIST     := $(BUILD)/dist
RELNAME   = mhdl-$(patsubst v%,%,$(VERSION))
RELBUILD  = CGO_ENABLED=0 $(GO) -C src build -trimpath -ldflags '-s -w -X main.version=$(VERSION)'

define pack
	mkdir -p $(DIST)/$(1)/std
	cp std/*.hdl $(DIST)/$(1)/std/
	cp LICENSE packaging/INSTALL.md $(DIST)/$(1)/
endef

dist: dist-linux dist-windows
	@if [ "$$(uname -s)" = Darwin ]; then $(MAKE) --no-print-directory dist-macos; fi

dist-linux:
	rm -rf $(DIST)/$(RELNAME)-linux-x64 $(DIST)/$(RELNAME)-linux-x64.tar.gz
	GOOS=linux GOARCH=amd64 $(RELBUILD) -o $(CURDIR)/$(DIST)/$(RELNAME)-linux-x64/ ./cmd/mhdl ./cmd/mips-disasm
	$(call pack,$(RELNAME)-linux-x64)
	tar -C $(DIST) -czf $(DIST)/$(RELNAME)-linux-x64.tar.gz $(RELNAME)-linux-x64

dist-windows:
	rm -rf $(DIST)/$(RELNAME)-windows-x64 $(DIST)/$(RELNAME)-windows-x64.zip
	GOOS=windows GOARCH=amd64 $(RELBUILD) -o $(CURDIR)/$(DIST)/$(RELNAME)-windows-x64/ ./cmd/mhdl ./cmd/mips-disasm
	$(call pack,$(RELNAME)-windows-x64)
	cd $(DIST) && zip -qr $(RELNAME)-windows-x64.zip $(RELNAME)-windows-x64

# Both architectures, joined into one binary by lipo and signed ad hoc, which
# Apple Silicon needs to run it.
dist-macos:
	rm -rf $(DIST)/$(RELNAME)-macos-universal $(DIST)/$(RELNAME)-macos-universal.tar.gz $(DIST)/macos-amd64 $(DIST)/macos-arm64
	for arch in amd64 arm64; do \
		GOOS=darwin GOARCH=$$arch $(RELBUILD) -o $(CURDIR)/$(DIST)/macos-$$arch/ ./cmd/mhdl ./cmd/mips-disasm || exit 1; \
	done
	mkdir -p $(DIST)/$(RELNAME)-macos-universal
	for p in mhdl mips-disasm; do \
		lipo -create -output $(DIST)/$(RELNAME)-macos-universal/$$p $(DIST)/macos-amd64/$$p $(DIST)/macos-arm64/$$p && \
		codesign --force --sign - $(DIST)/$(RELNAME)-macos-universal/$$p || exit 1; \
	done
	rm -rf $(DIST)/macos-amd64 $(DIST)/macos-arm64
	$(call pack,$(RELNAME)-macos-universal)
	tar -C $(DIST) -czf $(DIST)/$(RELNAME)-macos-universal.tar.gz $(RELNAME)-macos-universal

clean:
	rm -rf $(BUILD)

help:
	@echo 'make              build build/mhdl, build/mips-disasm and build/std'
	@echo 'make test         go vet, gofmt and go test'
	@echo 'make examples     build, then run examples/run_examples.sh'
	@echo 'make test-vscode  the tests of the VS Code extension (needs Node.js)'
	@echo 'make check        test, examples and test-vscode: everything before a commit'
	@echo 'make golden       rewrite examples/checks/*.golden'
	@echo 'make install      install in PREFIX (default /usr/local; PREFIX=~/.local needs no sudo)'
	@echo 'make uninstall    remove what install put in PREFIX'
	@echo 'make vsix         package the VS Code extension in build/'
	@echo 'make dist         the release archives in build/dist (macOS only on a Mac)'
	@echo 'make clean        remove build/'
