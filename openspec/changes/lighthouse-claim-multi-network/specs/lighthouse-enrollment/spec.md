# Spec Delta

## MODIFIED Requirements

### Requirement: Lighthouse-initiated claim

A lighthouse SHALL initialize its own identity keypair and Nebula keypair, start a public claim listener, and wait for a provider. It MUST NOT generate a claim code or print a claim URL during initialization. An operator SHALL mint a single-use, time-limited claim code and URL only through an explicit claim-code command.

#### Scenario: Lighthouse starts first

- **WHEN** an operator initializes a lighthouse
- **THEN** the lighthouse generates its keys, starts the claim listener, and reports that no claim URL exists

#### Scenario: Operator mints a claim code

- **WHEN** the operator runs the claim-code command
- **THEN** the lighthouse creates one active code with an expiry, prints the claim URL once, and stores only the code hash

#### Scenario: Claim code is single use

- **WHEN** a provider completes a claim with a code
- **THEN** the same code cannot be used by another provider

#### Scenario: Claim expires

- **WHEN** no provider claims the lighthouse before the code expires
- **THEN** the lighthouse rejects the expired code and requires a new claim code

#### Scenario: Claim code TTL is configurable

- **WHEN** the operator supplies a TTL to the claim-code command
- **THEN** the claim URL expires at that time and a later claim is rejected

### Requirement: Operator confirmation

A lighthouse SHALL accept a valid, unexpired, unused claim code without operator confirmation by default. An operator MAY enable claim approval, in which case the lighthouse SHALL expose the pending provider identity and control-plane fingerprint and MUST wait for an explicit accept or reject decision.

#### Scenario: Valid claim is auto-accepted

- **WHEN** a provider presents a valid, unexpired, unused claim code and approval is not enabled
- **THEN** the lighthouse binds the provider immediately, allocates its transfer and UDP ports, and returns the binding details

#### Scenario: Operator approves the provider

- **WHEN** approval is enabled, the lighthouse displays a pending claiming provider, and the operator confirms
- **THEN** the claim completes and the provider receives the binding details

#### Scenario: Operator rejects the provider

- **WHEN** approval is enabled and the operator rejects the claim
- **THEN** the lighthouse closes the connection, discards the claim, and does not bind the provider

#### Scenario: Approval mode is opt-in

- **WHEN** approval is not enabled in the lighthouse configuration
- **THEN** pending claims are not created and accept or reject commands report that there is nothing to approve

### Requirement: Lighthouse public endpoint reporting

The lighthouse SHALL report, for each binding, its public Nebula underlay address and the UDP port assigned to that binding during the claim. The provider SHALL record both per registration and include them in agent state alongside the transfer endpoint.

#### Scenario: Claim reports the underlay

- **WHEN** a lighthouse completes a claim
- **THEN** the provider records that binding's underlay address and UDP port and advertises them to agents

#### Scenario: Multiple bindings report distinct ports

- **WHEN** a lighthouse binds a second network
- **THEN** the second binding receives a different UDP port and reports its own underlay address

#### Scenario: Public address changes

- **WHEN** a lighthouse's public underlay address changes
- **THEN** the operator updates the lighthouse registration and the provider publishes the new underlay in state

### Requirement: Nebula identity provisioning

After a successful claim, the provider SHALL sign the lighthouse's Nebula certificate for the selected network, assign overlay addresses and groups for that binding, and send the CA bundle, blocklist, and configuration over the binding's tunnel. The lighthouse MUST validate the configuration before starting that binding's Nebula process.

#### Scenario: Lighthouse receives its certificate

- **WHEN** the provider provisions a binding
- **THEN** the lighthouse receives a signed certificate containing that binding's assigned overlay addresses and groups

#### Scenario: Each binding has a separate certificate

- **WHEN** one lighthouse binds two networks
- **THEN** each binding receives a certificate for its own network and CA bundle and uses a separate configuration directory

#### Scenario: Lighthouse config is validated

- **WHEN** the lighthouse receives a binding's configuration
- **THEN** it runs Nebula's config test and starts that binding's process only after validation succeeds

#### Scenario: Invalid configuration is rejected

- **WHEN** a binding's provisioned configuration fails validation
- **THEN** the lighthouse keeps waiting for a corrected configuration and reports the error to the provider

### Requirement: Reconnect persistence

After enrollment, the provider SHALL reconnect using its established identity rather than the claim code. The lighthouse SHALL persist each binding's provider association, transfer port, UDP port, Nebula key material, configuration, certificate, cache, and invite table across restarts.

#### Scenario: Provider reconnects without a code

- **WHEN** a provider reconnects after a network interruption
- **THEN** the lighthouse recognizes its identity and restores that binding's transfer port without a new claim

#### Scenario: Lighthouse restarts

- **WHEN** the lighthouse process restarts
- **THEN** it restores every enrolled binding, transfer port, UDP port, and Nebula instance

#### Scenario: Reconnect is binding-scoped

- **WHEN** one provider reconnects or disconnects
- **THEN** the other bindings' tunnels, transfer ports, and Nebula instances remain available

### Requirement: Revocation

Either the provider or the lighthouse operator SHALL be able to revoke one binding. Revocation MUST close that binding's transfer port, stop its Nebula process, remove its provider association and cache, and leave other bindings untouched. It MUST NOT create a replacement claim code.

#### Scenario: Provider revokes a lighthouse

- **WHEN** the provider revokes one lighthouse registration
- **THEN** the lighthouse closes that binding's transfer port and stops its Nebula instance

#### Scenario: Operator revokes a provider

- **WHEN** the lighthouse operator revokes a binding by ID or network name
- **THEN** only that binding is removed and the other bindings keep serving

#### Scenario: Revocation does not mint a claim URL

- **WHEN** a binding is revoked
- **THEN** no new claim code is generated and the operator must run the claim-code command to invite a replacement

## ADDED Requirements

### Requirement: Multiple networks per lighthouse instance

A lighthouse SHALL be able to bind multiple providers and networks. Each binding MUST have a distinct transfer port, UDP port, Nebula configuration directory, Nebula process, state cache, invite table, and tunnel. A network ID MUST be bound at most once per lighthouse instance.

#### Scenario: One instance serves two networks

- **WHEN** an operator claims the same lighthouse for a second network
- **THEN** the second binding receives its own transfer port, UDP port, Nebula instance, cache, and tunnel while the first binding keeps serving

#### Scenario: Same provider registers two networks

- **WHEN** one provider registers the same lighthouse for two of its networks
- **THEN** the lighthouse keeps two independent bindings and routes each provider tunnel by network

#### Scenario: Duplicate network is refused

- **WHEN** a claim would bind a network ID that is already bound on this lighthouse
- **THEN** the lighthouse rejects the claim without disturbing the existing binding

#### Scenario: One binding fails independently

- **WHEN** one binding's Nebula process or tunnel fails
- **THEN** the other bindings continue serving their networks

### Requirement: Per-binding Nebula supervision

The lighthouse SHALL supervise Nebula independently for each binding. Configured start, reload, and stop commands SHALL receive the binding identity and the binding configuration path. Stopping or failing one binding's Nebula process MUST NOT stop another binding's process.

#### Scenario: Commands are binding-scoped

- **WHEN** a binding's Nebula start, reload, or stop command runs
- **THEN** it receives that binding's identity and configuration path

#### Scenario: One child exits

- **WHEN** one binding's Nebula process exits unexpectedly
- **THEN** only that binding's process is restarted

#### Scenario: Revocation stops one child

- **WHEN** one binding is revoked
- **THEN** its Nebula process is stopped and the other bindings' processes keep running
