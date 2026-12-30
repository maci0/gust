BINDIR ?= $(HOME)/.local/bin
GO ?= go
VERSION ?= dev
REVISION := $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)

.PHONY: build install test check clean
build:
	GO="$(GO)" VERSION="$(VERSION)" REVISION="$(REVISION)" scripts/headless.sh scripts/build.sh bin/gust

install: build
	install -d "$(BINDIR)"
	install -m 755 bin/gust "$(BINDIR)/gust"

test:
	scripts/headless.sh $(GO) test ./...

check:
	scripts/headless-test.sh
	test -z "$$(gofmt -l cmd internal scripts docs)"
	scripts/headless.sh $(GO) vet ./...
	scripts/headless.sh $(GO) test -race ./...

clean:
	rm -rf bin dist

.PHONY: smoke
smoke: build
	scripts/zig-smoke.sh

.PHONY: fleetcheck shimbench
fleetcheck: build
	scripts/headless.sh go run ./scripts/fleetcheck

shimbench: build
	scripts/headless.sh zig build-exe internal/shim/shim.zig -Osafe -fsingle-threaded -fstrip -target x86_64-linux-musl -mcpu baseline -femit-bin=bin/zig-shim
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '-s -w' -o bin/shimbench ./scripts/shimbench
	scripts/headless.sh bin/shimbench -samples 24 -starts 300

.PHONY: traditional-smoke
traditional-smoke: build
	scripts/traditional-smoke.sh
