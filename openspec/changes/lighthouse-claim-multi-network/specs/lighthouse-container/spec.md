# Spec Delta

## MODIFIED Requirements

### Requirement: First-run initialization from environment

When the state directory has no `state.json`, the container entrypoint SHALL initialize the lighthouse once from environment configuration and then serve. It MUST NOT generate a claim code or print a claim URL. It SHALL log how to mint one manually. An initialized directory SHALL NOT be initialized again on restart.

#### Scenario: Empty volume is initialized

- **WHEN** the container starts with an empty state volume and a public host is configured
- **THEN** it creates the lighthouse identity and configuration, logs the manual claim-code command, and starts serving without a claim URL

#### Scenario: Existing state is reused

- **WHEN** the container restarts with an initialized state volume
- **THEN** it skips initialization and serves the existing instance without minting a claim code

#### Scenario: Missing public host fails clearly

- **WHEN** the state volume is empty and no public host is configured
- **THEN** the container exits with an actionable error instead of serving an unusable instance

#### Scenario: Automatic initialization can be refused

- **WHEN** automatic initialization is disabled and the state volume is empty
- **THEN** the container exits with instructions for an explicit initialization command

### Requirement: Claim URL retrieval and rotation

The operator SHALL mint a claim URL explicitly with the claim-code command, including when the container has no provider bound and when adding another network. Minting a new code SHALL invalidate the previous code and expiry. The container SHALL NOT mint a claim code automatically at startup, restart, or revocation.

#### Scenario: Claim URL is recovered after restart

- **WHEN** an unclaimed container restarts
- **THEN** the operator can request a new claim URL from the running instance with the claim-code command

#### Scenario: Operator mints a claim URL

- **WHEN** the operator runs the claim-code command inside the container
- **THEN** it prints a single-use claim URL and its expiry

#### Scenario: Claim URL expires

- **WHEN** the configured TTL passes without a claim
- **THEN** the container rejects the expired code and requires a new claim-code command

#### Scenario: Rotation invalidates the previous code

- **WHEN** the operator mints a new claim code
- **THEN** a provider presenting the previous code is rejected

#### Scenario: Adding another network

- **WHEN** the container already serves a provider and the operator mints a new code
- **THEN** a provider can claim another network without disturbing the existing binding

#### Scenario: No automatic generation

- **WHEN** the container starts or a binding is revoked
- **THEN** no claim code is generated automatically

### Requirement: Published port contract

The compose deployment SHALL publish the claim TCP port, the configured transfer TCP range, and the configured Nebula UDP range with identical host and container numbers. It SHALL NOT publish the admin endpoint and SHALL NOT require host networking.

#### Scenario: Public ports are reachable

- **WHEN** the compose service is running
- **THEN** the claim port, transfer range, and Nebula UDP range are reachable on the host

#### Scenario: Admin stays private

- **WHEN** the operator needs the admin commands
- **THEN** they run inside the container through `docker compose exec` and the admin port is not reachable from the host network

#### Scenario: Transfer port collision fails clearly

- **WHEN** any configured transfer port is already in use
- **THEN** container startup fails with a port allocation error instead of starting without that transfer port

#### Scenario: UDP range supports multiple networks

- **WHEN** the container binds a second network
- **THEN** the second binding receives another UDP port inside the published range

## ADDED Requirements

### Requirement: No-provider guidance in logs

When the container is serving without a provider binding and without an active claim code, it SHALL log an actionable command to mint one. The message SHALL name the manual claim-code command and the command to run it through the compose service.

#### Scenario: Empty lighthouse logs guidance

- **WHEN** the container starts with no provider binding and no active claim code
- **THEN** its logs show the claim-code command to run inside the container

#### Scenario: Expired code logs guidance

- **WHEN** the active claim code expires without a claim
- **THEN** the container logs that a new claim-code command is required
