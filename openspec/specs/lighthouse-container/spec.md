# lighthouse-container Specification

## Purpose

Defines how a public lighthouse is packaged, initialized, exposed, and operated as
a self-contained container image and release bundle.

## Requirements

### Requirement: Offline-loadable lighthouse image

The release SHALL provide a per-architecture image archive that loads without a
registry and runs the lighthouse without a source build. The image SHALL report
the release version through `fnl version`.

#### Scenario: Image loads and starts

- **WHEN** an operator loads the release archive and starts the compose service
  against an empty state volume
- **THEN** the lighthouse initializes and serves without building source or
  pulling an image

#### Scenario: Version is reported

- **WHEN** `fnl version` runs inside the image
- **THEN** it reports the release version used to build the archive

### Requirement: Pinned official Nebula binary

The image SHALL include a Nebula binary obtained from a pinned official
`nebulaoss/nebula` image. The image SHALL NOT download or build Nebula at
runtime.

#### Scenario: Nebula is present without runtime download

- **WHEN** the container starts without outbound internet access
- **THEN** the bundled Nebula binary is available and can validate a
  configuration

#### Scenario: Pinned version is used

- **WHEN** the bundled binary reports its version
- **THEN** it matches the version recorded for the release

### Requirement: First-run initialization from environment

When the state directory has no `state.json`, the container entrypoint SHALL
render `config.json` from environment configuration only if `config.json` is
missing, then exec `fnl serve`, which auto-initializes the lighthouse state. It
MUST NOT generate a claim code or print a claim URL. It SHALL log how to mint
one manually. An initialized directory SHALL NOT be initialized again on
restart.

#### Scenario: Empty volume is initialized

- **WHEN** the container starts with an empty state volume and a public host is
  configured
- **THEN** the entrypoint writes `config.json`, `fnl serve` creates the
  lighthouse identity and state, logs the manual claim-code command, and starts
  serving without a claim URL

#### Scenario: Existing state is reused

- **WHEN** the container restarts with an initialized state volume
- **THEN** it skips initialization and serves the existing instance without
  minting a claim code

#### Scenario: Existing config is preserved

- **WHEN** the state volume has a `config.json` but no `state.json`
- **THEN** the entrypoint does not overwrite the config and `fnl serve`
  initializes state from it

#### Scenario: Missing public host fails clearly

- **WHEN** the state volume has no `config.json`, no public host is configured,
  and automatic configuration is enabled
- **THEN** the container exits with an actionable error instead of serving an
  unusable instance

#### Scenario: Automatic initialization can be refused

- **WHEN** automatic initialization is disabled and the state volume has no
  `config.json`
- **THEN** the container exits with instructions to provide `config.json`
  instead of rendering one or invoking a removed init command

### Requirement: Claim URL retrieval and rotation

The operator SHALL mint a claim URL explicitly with the claim-code command,
including when the container has no provider bound and when adding another
network. Minting a new code SHALL invalidate the previous code and expiry. The
container SHALL NOT mint a claim code automatically at startup, restart, or
revocation.

#### Scenario: Claim URL is recovered after restart

- **WHEN** an unclaimed container restarts
- **THEN** the operator can request a new claim URL from the running instance
  with the claim-code command

#### Scenario: Operator mints a claim URL

- **WHEN** the operator runs the claim-code command inside the container
- **THEN** it prints a single-use claim URL and its expiry

#### Scenario: Claim URL expires

- **WHEN** the configured TTL passes without a claim
- **THEN** the container rejects the expired code and requires a new claim-code
  command

#### Scenario: Rotation invalidates the previous code

- **WHEN** the operator mints a new claim code
- **THEN** a provider presenting the previous code is rejected

#### Scenario: Adding another network

- **WHEN** the container already serves a provider and the operator mints a new
  code
- **THEN** a provider can claim another network without disturbing the existing
  binding

#### Scenario: No automatic generation

- **WHEN** the container starts or a binding is revoked
- **THEN** no claim code is generated automatically

### Requirement: Non-root runtime and volume ownership

The image SHALL run as a fixed non-root user. A fresh named volume SHALL be
writable by that user without host-side ownership changes. An unwritable bind
mount SHALL fail with a permission error instead of falling back to root.

#### Scenario: Named volume works without host preparation

- **WHEN** the container first starts on an empty named volume
- **THEN** it writes its state as the non-root user without a host `chown`

#### Scenario: Wrong bind-mount ownership is rejected

- **WHEN** a bind mount is owned by another user and is not writable
- **THEN** initialization fails with a permission error and the container does
  not run as root

### Requirement: Truthful health check

`fnl health` SHALL exit zero only when the loopback admin endpoint responds
successfully. It SHALL exit non-zero when the endpoint is unreachable or returns
a non-200 status, and SHALL NOT fall back to reading local state.

#### Scenario: Healthy control plane

- **WHEN** the lighthouse process and admin endpoint are running
- **THEN** `fnl health` exits zero

#### Scenario: Dead control plane

- **WHEN** the admin endpoint is unreachable while an initialized state file
  exists
- **THEN** `fnl health` exits non-zero and reports the connection error

### Requirement: Published port contract

The compose deployment SHALL publish the claim TCP port, the configured
transfer TCP range, and the configured Nebula UDP range with identical host and
container numbers. It SHALL NOT publish the admin endpoint and SHALL NOT
require host networking.

#### Scenario: Public ports are reachable

- **WHEN** the compose service is running
- **THEN** the claim port, transfer range, and Nebula UDP range are reachable on
  the host

#### Scenario: Admin stays private

- **WHEN** the operator needs the admin commands
- **THEN** they run inside the container through `docker compose exec` and the
  admin port is not reachable from the host network

#### Scenario: Transfer port collision fails clearly

- **WHEN** any configured transfer port is already in use
- **THEN** container startup fails with a port allocation error instead of
  starting without that transfer port

#### Scenario: UDP range supports multiple networks

- **WHEN** the container binds a second network
- **THEN** the second binding receives another UDP port inside the published
  range

### Requirement: No host control or elevated capabilities

The container SHALL run without access to the Docker socket and without host
networking, TUN, or elevated capabilities. The embedded Nebula process SHALL
operate with its TUN disabled.

#### Scenario: No Docker socket is mounted

- **WHEN** the service is inspected
- **THEN** it has no Docker socket mount and cannot start or stop sibling
  containers

#### Scenario: No network privileges are required

- **WHEN** the container starts with all capabilities dropped
- **THEN** the lighthouse and its Nebula child start and bind their configured
  ports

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

### Requirement: No-provider guidance in logs

When the container is serving without a provider binding and without an active
claim code, it SHALL log an actionable command to mint one. The message SHALL
name the manual claim-code command and the command to run it through the compose
service.

#### Scenario: Empty lighthouse logs guidance

- **WHEN** the container starts with no provider binding and no active claim
  code
- **THEN** its logs show the claim-code command to run inside the container

#### Scenario: Expired code logs guidance

- **WHEN** the active claim code expires without a claim
- **THEN** the container logs that a new claim-code command is required
