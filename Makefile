SHELL := /bin/sh
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/basilyes/friends_network/internal/version.Version=$(VERSION)
BIN := bin
DIST := dist
ARCHES := amd64 arm64
IMAGE_NAME ?= friendsnet/fnl
LIGHTHOUSE_ARCHES ?= $(ARCHES)

.PHONY: all build test test-docker test-e2e-docker test-e2e-nebula vet dist clean install-check deb rpm \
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

vet:
	go vet ./...

# Auto-cleans every binary-release artifact in $(DIST) (any version) before
# rebuilding, but leaves the lighthouse image archives in $(DIST)/lighthouse
# and the friendsnet-lighthouse-* bundles from `make dist-lighthouse` alone.
# `make clean` still wipes $(DIST) completely.
dist:
	@mkdir -p $(DIST)
	@find $(DIST) -maxdepth 1 -name 'friendsnet-*-linux-*' ! -name 'friendsnet-lighthouse-*' -exec rm -rf {} +
	@for arch in $(ARCHES); do \
	  mkdir -p $(DIST)/friendsnet-$(VERSION)-linux-$$arch; \
	  for b in fnd fn fnl; do \
	    CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/friendsnet-$(VERSION)-linux-$$arch/$$b ./cmd/$$b || exit 1; \
	  done; \
	  (cd $(DIST) && tar czf friendsnet-$(VERSION)-linux-$$arch.tar.gz friendsnet-$(VERSION)-linux-$$arch); \
	done
	cd $(DIST) && sha256sum friendsnet-$(VERSION)-linux-*.tar.gz > SHA256SUMS
	@echo "artifacts in $(DIST)"

# Per-architecture lighthouse container archives. `type=docker` produces an
# archive that `docker load` accepts on both classic and containerd daemons.
# Auto-cleans every existing image archive (any version) first;
# binary-release artifacts in $(DIST) are left alone.
lighthouse-image:
	@rm -rf $(DIST)/lighthouse
	@mkdir -p $(DIST)/lighthouse
	@for arch in $(LIGHTHOUSE_ARCHES); do \
	  echo "building lighthouse image for linux/$$arch"; \
	  docker buildx build --platform linux/$$arch \
	    --build-arg VERSION=$(VERSION) \
	    -f deploy/docker/Dockerfile.fnl \
	    -t $(IMAGE_NAME):$(VERSION)-linux-$$arch \
	    --output type=docker,dest=$(DIST)/lighthouse/friendsnet-lighthouse-$(VERSION)-linux-$$arch.tar \
	    . || exit 1; \
	done
	@echo "lighthouse image archives in $(DIST)/lighthouse"

# Offline bundle: image archive, compose file, environment example, guides, and
# checksums, wrapped in a tarball per architecture. Auto-cleans every existing
# lighthouse bundle (any version) first; binary-release artifacts in $(DIST)
# are left alone.
dist-lighthouse: lighthouse-image
	@find $(DIST) -maxdepth 1 -name 'friendsnet-lighthouse-*' -exec rm -rf {} +
	@for arch in $(LIGHTHOUSE_ARCHES); do \
	  name=friendsnet-lighthouse-$(VERSION)-linux-$$arch; \
	  dir=$(DIST)/$$name; \
	  img=$$name.tar; \
	  mkdir -p $$dir; \
	  cp $(DIST)/lighthouse/$$img $$dir/$$img; \
	  cp deploy/compose/lighthouse.yml $$dir/compose.yml; \
	  cp deploy/compose/lighthouse.env.example $$dir/lighthouse.env.example; \
	  sed -i "s|^FNL_IMAGE=.*|FNL_IMAGE=$(IMAGE_NAME):$(VERSION)-linux-$$arch|" $$dir/lighthouse.env.example; \
	  cp docs/provider.md $$dir/provider.md; \
	  cp docs/agent.md $$dir/agent.md; \
	  cp docs/lighthouse.md $$dir/lighthouse.md; \
	  cp docs/lighthouse-docker.md $$dir/lighthouse-docker.md; \
	  (cd $$dir && sha256sum $$img compose.yml lighthouse.env.example provider.md agent.md lighthouse.md lighthouse-docker.md > SHA256SUMS); \
	  (cd $(DIST) && tar czf $$name.tar.gz $$name); \
	done
	@echo "lighthouse bundles in $(DIST)"

# Container smoke test; requires a Docker daemon.
test-lighthouse-image:
	./scripts/smoke-lighthouse-image.sh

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
