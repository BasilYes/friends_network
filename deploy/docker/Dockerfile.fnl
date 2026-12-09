FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/fnl ./cmd/fnl

FROM debian:bookworm-slim
ARG NEBULA_VERSION=v1.12.0
ARG TARGETARCH=amd64
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && curl -fsSL "https://github.com/slackhq/nebula/releases/download/${NEBULA_VERSION}/nebula-linux-${TARGETARCH}.tar.gz" \
       | tar -xz -C /usr/local/bin \
    && apt-get purge -y curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/fnl /usr/local/bin/fnl
VOLUME ["/var/lib/friendsnet/lighthouse"]
ENTRYPOINT ["fnl"]
CMD ["serve", "--dir", "/var/lib/friendsnet/lighthouse/lh1"]
