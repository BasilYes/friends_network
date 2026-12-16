# agent-reconciliation Specification

## Purpose

Defines how the agent authenticates to lighthouses, retrieves provider-published encrypted state, applies it atomically, supervises per-membership Nebula instances, and keeps detailed health local.

## Requirements

### Requirement: Transfer endpoint selection and failover

The agent SHALL store the provider's advertised transfer endpoints and MUST try them in order for state sync until one serves its cached state. Enrollment SHALL use only the single endpoint carried in the invite. The agent SHALL accept a newer endpoint list from state and report which endpoint is in use.

#### Scenario: First endpoint fails

- **WHEN** the first transfer endpoint cannot serve state
- **THEN** the agent tries the next endpoint and continues when one succeeds

#### Scenario: Endpoint list is updated

- **WHEN** state advertises a newer transfer endpoint list
- **THEN** the agent records the list and uses it on subsequent polls

#### Scenario: No endpoint works

- **WHEN** every advertised transfer endpoint fails
- **THEN** the agent keeps the current configuration and reports the provider as unreachable

#### Scenario: Enrollment uses the designated endpoint

- **WHEN** an invitation names a single lighthouse
- **THEN** the agent uses only that endpoint for enrollment and does not fail over

### Requirement: Revisioned state

Provider-published state SHALL include a monotonically increasing revision. The agent MUST ignore a state revision older than the last applied revision and MUST apply a newer revision only after verifying its provider signature and binding.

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

### Requirement: Offline tolerance

When every advertised transfer endpoint is unreachable, the agent SHALL keep the last known good configuration and instance running, back off retries, and MUST NOT delete local state. When a lighthouse is reachable but the provider is offline, the agent SHALL continue to use valid cached state.

#### Scenario: Provider outage does not stop the tunnel

- **WHEN** all transfer endpoints are unreachable
- **THEN** the existing Nebula instance keeps running with its current certificate

#### Scenario: Recovery resumes polling

- **WHEN** a transfer endpoint is reachable again
- **THEN** the agent resumes polling and applies any newer revision

### Requirement: Leave membership

The agent SHALL support leaving a membership by disabling and stopping that instance's unit and removing its local state, optionally requesting revocation from the provider, without affecting other memberships. If disabling or stopping the unit fails, the agent SHALL report the error and preserve the membership so the operation can be retried.

#### Scenario: Leave one network

- **WHEN** the owner leaves one membership
- **THEN** the agent disables and stops only that instance's service and removes its state

#### Scenario: Other memberships continue

- **WHEN** one membership is removed
- **THEN** the remaining memberships keep running

#### Scenario: Service disable failure preserves the membership

- **WHEN** the membership service cannot be disabled or stopped
- **THEN** the agent reports the error and leaves the membership configuration and files intact

### Requirement: Membership service lifecycle

The agent SHALL manage each membership's service unit enabled state using configurable device-local commands (default `systemctl enable --now %s` on enable and `systemctl disable --now %s` on disable). Applying a membership SHALL ensure its unit is enabled before reload or restart, and an enable failure SHALL abort the apply and restore the previous configuration.

#### Scenario: Join enables the membership unit

- **WHEN** the agent applies a new membership
- **THEN** it runs the configured enable command for the membership's service unit before reloading or restarting the instance

#### Scenario: Enable failure aborts the apply

- **WHEN** the configured enable command fails while applying a membership
- **THEN** the agent restores the previous configuration, does not advance the applied revision, and reports the error

#### Scenario: Leave disables the membership unit

- **WHEN** the owner leaves a membership
- **THEN** the agent runs the configured disable command for that membership's service unit before removing its directory and state

### Requirement: Signed lighthouse requests

The agent SHALL authenticate every lighthouse connection with an Ed25519 signature bound to the provider, network, lighthouse, purpose, timestamp, nonce, and invite hash when enrolling. The lighthouse MUST reject invalid, stale, replayed, or wrong-audience requests.

#### Scenario: Valid state request is accepted

- **WHEN** the agent requests its cached state from the lighthouse with a valid signature
- **THEN** the lighthouse serves the matching entry

#### Scenario: Wrong lighthouse is rejected

- **WHEN** a signature made for one lighthouse is replayed to another lighthouse
- **THEN** the second lighthouse rejects the request

#### Scenario: Replayed request is rejected

- **WHEN** the agent reuses a nonce within the allowed clock window
- **THEN** the lighthouse rejects the request

### Requirement: Cache-first reconciliation

The agent SHALL fetch its per-host state from a lighthouse cache for periodic reconciliation. It MUST verify the provider signature, provider, network, host, device-key, revision, and state-ID binding before decrypting and applying a newer revision.

#### Scenario: Newer cached state is applied

- **WHEN** the agent retrieves a cached entry with a valid signature, correct binding, and a newer revision
- **THEN** it decrypts the blob, validates the state, and applies it atomically

#### Scenario: Stale cached state is ignored

- **WHEN** the cached revision is equal to or older than the last applied revision
- **THEN** the agent keeps the current configuration and does not reapply the state

#### Scenario: Invalid cache entry is rejected

- **WHEN** the signature, provider, network, host, device key, revision, state ID, or decryption does not verify
- **THEN** the agent rejects the entry and does not apply it

#### Scenario: Cache miss is reported

- **WHEN** no cached entry exists for the agent
- **THEN** the agent reports that no state is available and keeps the current configuration

### Requirement: Provider signing trust anchor

The agent SHALL store the provider's control-plane signing public key from the invite trust anchor and MUST use it to verify cached state. It MUST reject cached state signed by any other key.

#### Scenario: Invite carries the signing key

- **WHEN** an agent joins a provider
- **THEN** it records the provider control-plane signing public key alongside the existing fingerprint

#### Scenario: Wrong signer is rejected

- **WHEN** a cached blob is not signed by the trusted provider key
- **THEN** the agent rejects it

#### Scenario: Identity rotation requires a new trust anchor

- **WHEN** the provider rotates its control-plane identity
- **THEN** cached state signed by the old or an unknown key is not trusted without a new invite or trust anchor

### Requirement: Provider-pushed renewal

The agent MUST NOT request certificate renewal from the provider. It SHALL apply a newer cached revision that contains a renewed certificate using the existing reload or restart rules, and SHALL warn locally when expiry approaches.

#### Scenario: Renewed state is applied from cache

- **WHEN** the provider publishes a newer revision containing a renewed certificate
- **THEN** the agent applies it from the lighthouse cache without sending a renewal request

#### Scenario: Agent does not request renewal

- **WHEN** a certificate reaches the renewal threshold
- **THEN** the agent waits for a provider-pushed revision and continues using the current certificate meanwhile

#### Scenario: Expired certificate is replaced by a pushed state

- **WHEN** the provider reissues an expired certificate without an invite
- **THEN** the agent applies the newer cached revision and recovers the instance

### Requirement: No provider data path

The agent MUST NOT connect to the provider for state, renewal, or health. The only host payload that may reach the provider is an invitation acceptance relayed by the lighthouse.

#### Scenario: Agent never dials the provider

- **WHEN** the agent reconciles, renews, or reports health
- **THEN** it uses only a lighthouse transfer endpoint and never a provider address

#### Scenario: Invitation acceptance is the only provider-bound payload

- **WHEN** the agent accepts an invitation
- **THEN** it sends the encrypted acceptance through the lighthouse and sends no other payload to the provider

### Requirement: Local health and observed activity

The agent SHALL keep detailed instance health locally for `fn status`. The provider SHALL receive only lighthouse-observed last-seen and applied-revision information, not host health payloads.

#### Scenario: Local health remains available

- **WHEN** the owner runs `fn status`
- **THEN** instance state, certificate expiry, last handshake, and local errors are shown

#### Scenario: Provider does not receive health details

- **WHEN** the agent applies state or observes a failed instance
- **THEN** it does not send instance state or handshake details to the provider

### Requirement: Serialized configuration updates

The agent SHALL serialize every production write to `<agent-dir>/config.json` with an exclusive advisory lock and reload the latest on-disk configuration before applying a change. Concurrent `fn join`, `fn leave`, `fn expose`, `Agent.Open`, and daemon reconciliation passes MUST NOT overwrite each other's configuration changes. Unlocked snapshot helpers MUST NOT be used by production paths.

#### Scenario: Join survives a daemon reconciliation pass

- **WHEN** `fn join` adds a membership while `fn daemon` is running
- **THEN** the membership is still present in `config.json` after the daemon's next pass

#### Scenario: Leave is not undone by the daemon

- **WHEN** `fn leave` removes one membership while `fn daemon` is running
- **THEN** the removed membership stays absent and other memberships remain intact

#### Scenario: Concurrent CLI changes are preserved

- **WHEN** separate CLI commands modify different memberships or provider records concurrently
- **THEN** all of their changes are present after both complete

#### Scenario: Concurrent first open preserves an update

- **WHEN** `Agent.Open` creates or loads the config concurrently with an update
- **THEN** the update's membership is still present in `config.json`

### Requirement: Serialized exposure updates

The agent SHALL serialize every production write to `<agent-dir>/expose.yaml` with an exclusive advisory lock and reload the latest document before applying a change. Concurrent `fn expose add` or `fn expose rm` commands MUST preserve each other's exposure entries.

#### Scenario: Concurrent additions both survive

- **WHEN** two `fn expose add` commands add entries for different memberships concurrently
- **THEN** both entries are present in `expose.yaml` after both complete

### Requirement: Unique TUN assignment

Memberships MUST NOT share a TUN device name. `fn join` SHALL validate duplicate memberships and conflicts against the latest on-disk configuration under the config lock and allocate the next free TUN when a concurrent join claimed the chosen name.

#### Scenario: Concurrent joins do not share a TUN

- **WHEN** two `fn join` commands enroll different memberships concurrently
- **THEN** both succeed and their persisted memberships have distinct TUN names

### Requirement: Reconciliation observation merge

Reconciliation SHALL persist daemon-owned membership observations by merging into the freshest on-disk configuration rather than saving the snapshot loaded at daemon startup. It MUST NOT resurrect a membership removed during the pass and MUST NOT replace a membership state with a lower applied revision.

#### Scenario: Removed membership is not resurrected

- **WHEN** a membership is removed while a reconciliation pass for it is in flight
- **THEN** pass completion does not recreate its configuration record

#### Scenario: Newer revision is not regressed

- **WHEN** another process records a newer applied revision during a reconciliation pass
- **THEN** pass completion preserves the newer revision

#### Scenario: Membership added while the daemon runs is picked up

- **WHEN** a membership is written to `config.json` on disk while `fn daemon` is running
- **THEN** the next reconciliation pass loads and reconciles that membership
