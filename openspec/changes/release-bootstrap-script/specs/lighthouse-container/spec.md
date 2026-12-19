# Spec Delta

## MODIFIED Requirements

### Requirement: Release bundle

The release SHALL provide per-architecture raw Lighthouse image archives named
`friendsnet-lighthouse-linux-<arch>.tar` that `docker load` accepts directly.
It MUST NOT wrap the Docker image archive inside a release tarball bundle. The
bootstrap script SHALL fetch the compose file and environment example from the
release tag's repository source. The binary `make dist` target SHALL remain
usable on a host without Docker.

#### Scenario: Raw image archive is published

- **WHEN** the release workflow completes for a tag
- **THEN** the release attaches `friendsnet-lighthouse-linux-amd64.tar` and `friendsnet-lighthouse-linux-arm64.tar` and no `.tar.gz` bundle containing a Docker `.tar` inside

#### Scenario: Raw image loads without a source build

- **WHEN** an operator loads the published image archive on a fresh host
- **THEN** the image is available for `docker compose up -d` without building source or pulling an image

#### Scenario: Bundle is self-contained

- **WHEN** the bootstrap script prepares the Lighthouse Docker files for a release
- **THEN** the raw image archive, `compose.yml`, and `lighthouse.env.example` for that release tag are staged in the current directory

#### Scenario: Compose files come from the release tag

- **WHEN** the bootstrap script prepares the Lighthouse Docker files for a release
- **THEN** `compose.yml` and `lighthouse.env.example` come from that release tag's repository source

#### Scenario: Binary release does not require Docker

- **WHEN** `make dist` runs on a host without Docker
- **THEN** the binary archives are produced successfully
