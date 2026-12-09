SHELL := /bin/sh
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/basilyes/friends_network/internal/version.Version=$(VERSION)
BIN := bin
DIST := dist
ARCHES := amd64 arm64

.PHONY: all build test test-docker test-e2e-docker test-e2e-nebula vet dist clean install-check deb rpm

all: build

build:
	@mkdir -p $(BIN)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/fnd ./cmd/fnd
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/fn ./cmd/fn
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/fnl ./cmd/fnl

test:
	go test ./... -count=1

# Container-only test runs. Nothing is built or executed on the host.
test-docker:
	docker build -f deploy/docker/Dockerfile.test -t friendsnet/test:local .
	docker run --rm friendsnet/test:local go test ./... -count=1

# Multi-container end-to-end topology: two providers, two lighthouses, and
# three device agents on a private compose network. No host ports are used.
test-e2e-docker:
	./scripts/docker-e2e.sh

# Real-Nebula data plane: two device containers create TUN interfaces and ping
# each other over the overlay. Requires /dev/net/tun and NET_ADMIN.
test-e2e-nebula:
	./scripts/docker-e2e-nebula.sh

vet:
	go vet ./...

dist: clean
	@mkdir -p $(DIST)
	@for arch in $(ARCHES); do \
	  mkdir -p $(DIST)/friendsnet-$(VERSION)-linux-$$arch; \
	  for b in fnd fn fnl; do \
	    CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/friendsnet-$(VERSION)-linux-$$arch/$$b ./cmd/$$b || exit 1; \
	  done; \
	  (cd $(DIST) && tar czf friendsnet-$(VERSION)-linux-$$arch.tar.gz friendsnet-$(VERSION)-linux-$$arch); \
	done
	cd $(DIST) && sha256sum *.tar.gz > SHA256SUMS
	@echo "artifacts in $(DIST)"

# nfpm is optional; install from https://nfpm.goreleaser.com/ if you want deb/rpm.
deb rpm:
	@command -v nfpm >/dev/null || { echo "nfpm not installed" >&2; exit 1; }
	VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p $@ -t $(DIST)

install-check: build
	./$(BIN)/fnd version
	./$(BIN)/fn version
	./$(BIN)/fnl version

clean:
	rm -rf $(BIN) $(DIST)
