SHELL := /bin/sh
VERSION ?= $(shell cat VERSION)
LDFLAGS := -s -w -X github.com/basilyes/friends_network/internal/version.Version=$(VERSION)
BIN := bin
DIST := dist
ARCHES := amd64 arm64
IMAGE_NAME ?= friendsnet/fnl
LIGHTHOUSE_ARCHES ?= $(ARCHES)

.PHONY: all build test test-docker test-e2e-docker test-e2e-nebula test-installer test-bootstrap vet dist clean install-check deb rpm \
	lighthouse-image dist-lighthouse test-lighthouse-image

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

test-installer:
	./scripts/test-installer.sh

test-bootstrap:
	./scripts/test-get-friendsnet.sh

vet:
	go vet ./...

# Replaces the stable binary-release artifacts in $(DIST), but leaves the
# lighthouse image archives in $(DIST)/lighthouse and the raw
# friendsnet-lighthouse-linux-*.tar release archives from
# `make dist-lighthouse` alone. `make clean` still wipes $(DIST) completely.
dist:
	@mkdir -p $(DIST)
	@rm -rf $(DIST)/friendsnet-linux-*/ $(DIST)/friendsnet-linux-*.tar.gz
	@for arch in $(ARCHES); do \
	  mkdir -p $(DIST)/friendsnet-linux-$$arch/systemd; \
	  for b in fnd fn fnl; do \
	    CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/friendsnet-linux-$$arch/$$b ./cmd/$$b || exit 1; \
	  done; \
	  install -m 0755 deploy/install.sh $(DIST)/friendsnet-linux-$$arch/install.sh; \
	  cp deploy/systemd/*.service.in $(DIST)/friendsnet-linux-$$arch/systemd/; \
	  (cd $(DIST) && tar czf friendsnet-linux-$$arch.tar.gz friendsnet-linux-$$arch); \
	done
	cd $(DIST) && sha256sum friendsnet-linux-*.tar.gz > SHA256SUMS
	@echo "artifacts in $(DIST)"

# Per-architecture lighthouse container archives tagged `latest`. `type=docker`
# produces an archive that `docker load` accepts on both classic and containerd
# daemons. Replaces the stable image archives first; binary-release artifacts in
# $(DIST) are left alone.
lighthouse-image:
	@rm -rf $(DIST)/lighthouse
	@mkdir -p $(DIST)/lighthouse
	@for arch in $(LIGHTHOUSE_ARCHES); do \
	  echo "building lighthouse image for linux/$$arch"; \
	  docker buildx build --platform linux/$$arch \
	    --build-arg VERSION=$(VERSION) \
	    -f deploy/docker/Dockerfile.fnl \
	    -t $(IMAGE_NAME):latest \
	    --output type=docker,dest=$(DIST)/lighthouse/friendsnet-lighthouse-linux-$$arch.tar \
	    . || exit 1; \
	done
	@echo "lighthouse image archives in $(DIST)/lighthouse"

# Stable raw Docker image archives for release assets. Removes stale Lighthouse
# bundle directories and archives, then copies each raw per-architecture image
# archive to $(DIST)/friendsnet-lighthouse-linux-<arch>.tar. Binary-release
# artifacts in $(DIST) are left alone.
dist-lighthouse: lighthouse-image
	@rm -rf $(DIST)/friendsnet-lighthouse-linux-*/
	@rm -f $(DIST)/friendsnet-lighthouse-linux-*.tar.gz $(DIST)/friendsnet-lighthouse-linux-*.tar
	@for arch in $(LIGHTHOUSE_ARCHES); do \
	  name=friendsnet-lighthouse-linux-$$arch; \
	  cp $(DIST)/lighthouse/$$name.tar $(DIST)/$$name.tar; \
	done
	@echo "lighthouse raw image archives in $(DIST)"

# Container smoke test; requires a Docker daemon.
test-lighthouse-image:
	./scripts/smoke-lighthouse-image.sh

# nfpm is optional; install from https://nfpm.goreleaser.com/ if you want deb/rpm.
deb rpm:
	@command -v nfpm >/dev/null || { echo "nfpm not installed" >&2; exit 1; }
	@mkdir -p $(DIST)
	@for arch in $(ARCHES); do \
	  ARCH=$$arch VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p $@ -t $(DIST)/friendsnet-linux-$$arch.$@ || exit 1; \
	done

install-check: build
	./$(BIN)/fnd version
	./$(BIN)/fn version
	./$(BIN)/fnl version

clean:
	rm -rf $(BIN) $(DIST)
