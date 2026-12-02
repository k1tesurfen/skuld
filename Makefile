# skuld: Notion tasks from the terminal

PREFIX ?= $(HOME)/.local
# zsh completion: Homebrew's site-functions directory is on zsh's default fpath.
ZSH_COMPLETIONS ?= $(shell brew --prefix 2>/dev/null || echo /usr/local)/share/zsh/site-functions

VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo dev) ($(shell date +%Y-%m-%d\ %H:%M))
AGENTS  = $(HOME)/Library/LaunchAgents

.PHONY: all build test vet smoke install update uninstall clean

all: build

build:
	go build -ldflags "-X 'github.com/k1tesurfen/skuld/internal/cli.Version=$(VERSION)'" -o bin/skuld ./cmd/skuld

test:
	go test ./...

vet:
	go vet ./...

# smoke: read-only calls against the live Notion API (needs `skuld login`).
smoke: build
	bin/skuld ls
	bin/skuld ls --json >/dev/null && echo "ls --json ok"
	bin/skuld now || true

install: build
	mkdir -p $(PREFIX)/bin
	install -m 0755 bin/skuld $(PREFIX)/bin/skuld
	@if [ -w "$(ZSH_COMPLETIONS)" ]; then bin/skuld completion zsh > "$(ZSH_COMPLETIONS)/_skuld" && echo "Installed zsh completion $(ZSH_COMPLETIONS)/_skuld"; \
	else echo "Skipped zsh completion ($(ZSH_COMPLETIONS) not writable) — see README"; fi
	@echo "Installed $(PREFIX)/bin/skuld ($$($(PREFIX)/bin/skuld --version))"
	@# Re-install the daemon if one is set up: rewrites its LaunchAgent and restarts it on the new binary.
	@if [ -f $(AGENTS)/skuld.daemon.plist ]; then $(PREFIX)/bin/skuld daemon install; \
	else echo "No daemon set up — \`skuld daemon install\` starts the watcher."; fi

# update: pull the latest commits, run the tests, then install and restart everything.
update:
	git pull --ff-only
	$(MAKE) test
	$(MAKE) install

uninstall:
	@if [ -f $(AGENTS)/skuld.daemon.plist ]; then $(PREFIX)/bin/skuld daemon uninstall; fi
	rm -f $(PREFIX)/bin/skuld
	rm -f "$(ZSH_COMPLETIONS)/_skuld"

clean:
	rm -rf bin build
