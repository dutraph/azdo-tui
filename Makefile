BIN := azdo
PKG := ./cmd/azdo

# PREFIX is the install root. Override on the command line, e.g.
#   make install PREFIX=$HOME/.local
# Default is /usr/local — that matches every other Unix tool and works
# without sudo on macOS as long as /usr/local/bin is writable by your
# user, which it is on a default Homebrew install. If it isn't, run
# `make install` with sudo or set PREFIX to somewhere user-writable.
PREFIX  ?= /usr/local
BINDIR  := $(PREFIX)/bin
DESTDIR ?=

# VERSION is stamped into the binary at build time via -ldflags. The
# canonical source of truth is the VERSION file at the repo root —
# `make build` reads it, `make install` bumps the patch (or accepts an
# explicit override) and rewrites it. So a typical release cycle is:
#
#   make install                  → 0.1.0 → 0.1.1 (patch bumped)
#   make install                  → 0.1.1 → 0.1.2
#   make install VERSION=0.2.0    → 0.1.2 → 0.2.0 (explicit)
#   make install VERSION=1.0.0    → 0.2.0 → 1.0.0 (explicit)
#   make version                  → prints the current VERSION
#
# The new value is written to VERSION before the build, so the binary
# you end up installing always reports the same version you'll see on
# disk. Commit VERSION after a release if you want the bump to stick
# in git.
VERSION_FILE := VERSION
VERSION      ?=

# STRIP_LD strips the symbol table + debug info so the installed
# binary is smaller. Toggle with STRIP_LD= on the command line if
# you want a symboled build for debugging.
STRIP_LD ?= -s -w

.PHONY: build run tidy clean fmt vet install uninstall test help version

help:
	@echo "azdo — Azure DevOps TUI"
	@echo ""
	@echo "Common targets:"
	@echo "  make            build the binary in this directory ($(BIN))"
	@echo "  make run        build then launch the TUI"
	@echo "  make install    bump patch in VERSION, build, install"
	@echo "                  (set explicit version: make install VERSION=0.2.0)"
	@echo "                  (install elsewhere:   make install PREFIX=\$$HOME/.local)"
	@echo "  make uninstall  remove the installed binary"
	@echo "  make version    print the current version from $(VERSION_FILE)"
	@echo "  make login      build then run \`./$(BIN) login\`"
	@echo "  make test       run go test ./..."
	@echo "  make fmt        gofmt -w ."
	@echo "  make vet        go vet ./..."
	@echo "  make tidy       go mod tidy"
	@echo "  make clean      remove the local build artifact"

# build reads VERSION at recipe time (inside a shell snippet) so the
# Makefile doesn't cache a stale value between back-to-back targets.
# We stamp the version into main.version via -ldflags -X.
build:
	@v="$$(cat $(VERSION_FILE) 2>/dev/null | tr -d '[:space:]')"; \
	[ -n "$$v" ] || v=dev; \
	echo "Building $(BIN) v$$v..."; \
	go build -ldflags '$(STRIP_LD) -X github.com/dutraph/azdo-tui/internal/version.Version='"$$v" -o $(BIN) $(PKG)

run: build
	./$(BIN)

login: build
	./$(BIN) login

# install: bump (or set) version, build with the new version stamped
# in, then copy to $(DESTDIR)$(BINDIR). All in one shell so the
# variables flow through; otherwise make would re-parse each line
# and lose them.
#
# Semver bump rule: when VERSION is not passed on the command line we
# auto-bump the patch (the third number). If you want to set major /
# minor / a pre-release, pass VERSION=x.y.z explicitly.
install:
	@current="$$(cat $(VERSION_FILE) 2>/dev/null | tr -d '[:space:]')"; \
	[ -n "$$current" ] || current="0.0.0"; \
	if [ -n "$(VERSION)" ]; then \
		new="$(VERSION)"; \
		echo "Setting version: $$current → $$new"; \
	else \
		new=$$(echo "$$current" | awk -F. '{ \
			if (NF != 3) { print "ERR" } \
			else { printf "%d.%d.%d", $$1, $$2, $$3 + 1 } \
		}'); \
		if [ "$$new" = "ERR" ]; then \
			echo "ERROR: $(VERSION_FILE) has an unexpected value ($$current). Expected MAJOR.MINOR.PATCH."; \
			echo "Fix it manually, then re-run, e.g. \`echo 0.1.0 > $(VERSION_FILE)\`."; \
			exit 1; \
		fi; \
		echo "Bumping patch:  $$current → $$new"; \
	fi; \
	echo "$$new" > $(VERSION_FILE); \
	echo "Building $(BIN) v$$new..."; \
	go build -ldflags '$(STRIP_LD) -X github.com/dutraph/azdo-tui/internal/version.Version='"$$new" -o $(BIN) $(PKG); \
	install -d $(DESTDIR)$(BINDIR); \
	install -m 0755 $(BIN) $(DESTDIR)$(BINDIR)/$(BIN); \
	echo ""; \
	echo "Installed $(BIN) v$$new → $(DESTDIR)$(BINDIR)/$(BIN)"; \
	echo "Reminder: commit $(VERSION_FILE) so the bump sticks in git."

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/$(BIN)
	@echo "Removed $(DESTDIR)$(BINDIR)/$(BIN)"

# version just prints the current VERSION contents. Useful for CI
# scripts (`make -s version` is quiet enough to capture in a var).
version:
	@v="$$(cat $(VERSION_FILE) 2>/dev/null | tr -d '[:space:]')"; \
	if [ -z "$$v" ]; then \
		echo "no $(VERSION_FILE) file yet (run \`echo 0.1.0 > $(VERSION_FILE)\`)"; \
	else \
		echo "$$v"; \
	fi

test:
	go test ./...

tidy:
	go mod tidy

fmt:
	gofmt -w .

vet:
	go vet ./...

clean:
	rm -f $(BIN)
