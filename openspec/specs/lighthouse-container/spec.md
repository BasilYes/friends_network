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
initialize the lighthouse once from environment configuration, print the claim
URL, and then serve. An initialized directory SHALL NOT be initialized again on
restart.

#### Scenario: Empty volume is initialized

- **WHEN** the container starts with an empty state volume and a public host is
  configured
- **THEN** it creates the lighthouse identity, configuration, and claim code,
  prints the claim URL, and starts serving

#### Scenario: Existing state is reused

- **WHEN** the container restarts with an initialized state volume
- **THEN** it skips initialization and serves the existing instance

#### Scenario: Missing public host fails clearly

- **WHEN** the state volume is empty and no public host is configured
- **THEN** the container exits with an actionable error instead of serving an
  unusable instance

#### Scenario: Automatic initialization can be refused

- **WHEN** automatic initialization is disabled and the state volume is empty
- **THEN** the container exits with instructions for an explicit initialization
  command

### Requirement: Claim URL retrieval and rotation

While no provider is bound, the operator SHALL be able to retrieve a fresh claim
URL from the running container. Rotating the claim code SHALL invalidate the
previous code and expiry.

#### Scenario: Claim URL is recovered after restart

- **WHEN** an unclaimed container restarts
- **THEN** the operator can request a new claim URL from the running instance

#### Scenario: Rotation invalidates the previous code

- **WHEN** the operator rotates the claim code
- **THEN** a provider presenting the previous code is rejected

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

The compose deployment SHALL publish the claim TCP port, the transfer TCP port,
and the Nebula UDP port with identical host and container numbers. It SHALL NOT
publish the admin endpoint and SHALL NOT require host networking.

#### Scenario: Public ports are reachable

- **WHEN** the compose service is running
- **THEN** the claim port, transfer port, and Nebula UDP port are reachable on
  the host

#### Scenario: Admin stays private

- **WHEN** the operator needs the admin commands
- **THEN** they run inside the container through `docker compose exec` and the
  admin port is not reachable from the host network

#### Scenario: Transfer port collision fails clearly

- **WHEN** the configured host transfer port is already in use
- **THEN** container startup fails with a port allocation error instead of
  starting without a transfer port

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

The release SHALL provide a per-architecture bundle containing the image
archive, compose file, environment example, the operator guides covering
enrollment, and checksums. The binary `make dist` target SHALL remain usable on
a host without Docker.

#### Scenario: Bundle is self-contained

- **WHEN** an operator extracts a release bundle on a fresh host
- **THEN** the image, compose file, environment template, and operator guides
  are present and the checksums verify

#### Scenario: Binary release does not require Docker

- **WHEN** `make dist` runs on a host without Docker
- **THEN** the binary archives are produced successfully
