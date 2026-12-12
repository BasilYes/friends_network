# syntax=docker/dockerfile:1

# Nebula is taken from the digest-pinned official image so the release records
# exactly which binary it shipped. The default pins the 1.12.0 index; override
# NEBULA_IMAGE only when you keep the digest in the release notes.
ARG NEBULA_IMAGE=nebulaoss/nebula:1.12.0@sha256:e683373d49643216e32286c6c09b8fabe2e66d9318296e67a3f0a62739ae17e7
FROM ${NEBULA_IMAGE} AS nebula

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/basilyes/friends_network/internal/version.Version=${VERSION}" \
      -o /out/fnl ./cmd/fnl

FROM debian:bookworm-slim
ARG VERSION=dev

LABEL org.opencontainers.image.title="friendsnet lighthouse" \
      org.opencontainers.image.description="friendsnet lighthouse and transfer node" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/basilyes/friends_network"

# ca-certificates is the only runtime package the binary needs; curl is not
# shipped, so the container health check uses `fnl health`.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 friendsnet \
    && useradd --uid 10001 --gid 10001 --no-create-home --shell /usr/sbin/nologin friendsnet \
    && mkdir -p /var/lib/friendsnet/lighthouse \
    && chown -R 10001:10001 /var/lib/friendsnet

COPY --from=nebula /nebula /usr/local/bin/nebula
COPY --from=build /out/fnl /usr/local/bin/fnl
COPY deploy/docker/fnl-entrypoint.sh /usr/local/bin/fnl-entrypoint
RUN chmod 0755 /usr/local/bin/fnl-entrypoint

# Keep every fnl invocation (entrypoint, health check, compose exec) pointed at
# the state volume even when the caller does not pass --dir.
ENV FNL_DIR=/var/lib/friendsnet/lighthouse

# A fresh named volume inherits this ownership, so no host chown is needed.
USER 10001:10001
VOLUME ["/var/lib/friendsnet/lighthouse"]
ENTRYPOINT ["/usr/local/bin/fnl-entrypoint"]
