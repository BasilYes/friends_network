# agent-reconciliation Specification

## Purpose

Defines how the agent authenticates to providers, reaches them through lighthouse transfer endpoints, polls desired state, applies it atomically, supervises per-membership Nebula instances, and reports health.

## Requirements

### Requirement: Signed state requests

The agent SHALL authenticate every provider request with an Ed25519 signature bound to the provider identifier, method, path, body hash, and timestamp. The provider MUST reject invalid signatures and stale or replayed requests, and changing transfer endpoints MUST NOT invalidate a valid provider identity.

#### Scenario: Valid signature is accepted

- **WHEN** the agent sends a correctly signed request to its provider through a transfer endpoint
- **THEN** the provider accepts the request

#### Scenario: Wrong provider is rejected

- **WHEN** a signature made for one provider is replayed to another provider
- **THEN** the second provider rejects the request

#### Scenario: Lighthouse change does not break the signature

- **WHEN** the same provider is reached through a different lighthouse transfer endpoint
- **THEN** the existing provider-bound signature remains valid

#### Scenario: Stale request is rejected

- **WHEN** a request timestamp is outside the allowed clock skew
- **THEN** the provider rejects the request

### Requirement: Transfer endpoint selection and failover

The agent SHALL store the provider's advertised transfer endpoints and MUST try them in order until one reaches the provider. The agent SHALL accept a newer endpoint list from state and report which endpoint is in use.

#### Scenario: First endpoint fails

- **WHEN** the first transfer endpoint is unreachable
- **THEN** the agent tries the next endpoint and continues when one succeeds

#### Scenario: Endpoint list is updated

- **WHEN** state advertises a newer transfer endpoint list
- **THEN** the agent records the list and uses it on subsequent polls

#### Scenario: No endpoint works

- **WHEN** every advertised transfer endpoint fails
- **THEN** the agent keeps the current configuration and reports the provider as unreachable

### Requirement: Revisioned state

Provider state SHALL include a monotonically increasing revision. The agent MUST ignore a state revision older than the last applied revision and MUST apply a newer revision only after validation.

#### Scenario: Stale revision is ignored

- **WHEN** the agent receives a state revision older than the one it already applied
- **THEN** it ignores the state and keeps the current configuration

#### Scenario: New revision is applied

- **WHEN** the agent receives a newer valid revision
- **THEN** it applies the state and records the revision

### Requirement: Atomic application

The agent SHALL stage new files, validate the generated configuration with Nebula's config test, atomically replace the live files, reload or restart the instance, and roll back to the last known good configuration if validation or the health check fails.

#### Scenario: Invalid configuration rolls back

- **WHEN** a generated configuration fails Nebula's config test
- **THEN** the agent keeps the previous configuration and reports the validation error

#### Scenario: Successful apply

- **WHEN** a generated configuration passes validation
- **THEN** the agent replaces the files, reloads or restarts the instance, and confirms health

### Requirement: Per-membership instance supervision

The agent SHALL run one Nebula instance per membership with a unique local TUN device, isolated configuration directory, and independent service unit. Non-lighthouse instances MUST use a dynamic listen port; lighthouses MUST use a fixed port.

#### Scenario: Two memberships run independently

- **WHEN** a device has two memberships
- **THEN** it runs two Nebula instances with distinct TUN devices, service units, and transfer endpoints

#### Scenario: Instance failure is isolated

- **WHEN** one Nebula instance fails
- **THEN** the other instances continue running and the agent reports the failure

### Requirement: Health reporting

The agent SHALL report the applied revision, certificate fingerprint and expiry, instance state, last handshake, transfer endpoint in use, and agent version to each provider. The provider SHALL expose the last-seen time for each host.

#### Scenario: Provider sees host health

- **WHEN** the agent completes a poll
- **THEN** the provider records the applied revision, certificate expiry, transfer endpoint, and last-seen time

#### Scenario: Offline host is visible

- **WHEN** an agent stops polling
- **THEN** the provider marks the host as stale or offline after a configured threshold

### Requirement: Offline tolerance

When every advertised transfer endpoint is unreachable, the agent SHALL keep the last known good configuration and instance running, back off retries, and MUST NOT delete local state.

#### Scenario: Provider outage does not stop the tunnel

- **WHEN** all transfer endpoints are unreachable
- **THEN** the existing Nebula instance keeps running with its current certificate

#### Scenario: Recovery resumes polling

- **WHEN** a transfer endpoint reaches the provider again
- **THEN** the agent resumes polling and applies any newer revision

### Requirement: Leave membership

The agent SHALL support leaving a membership by stopping and removing that instance and its local state, optionally requesting revocation from the provider, without affecting other memberships.

#### Scenario: Leave one network

- **WHEN** the owner leaves one membership
- **THEN** the agent removes only that instance and its state

#### Scenario: Other memberships continue

- **WHEN** one membership is removed
- **THEN** the remaining memberships keep running
