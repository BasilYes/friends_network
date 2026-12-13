# lighthouse-enrollment Specification

## Purpose

Defines the reverse enrollment flow for a lighthouse: the lighthouse starts first with a claim code and keys, then its provider connects outbound to claim it, establish the transfer tunnel, and provision its Nebula identity.

## Requirements

### Requirement: Lighthouse-initiated claim

A lighthouse SHALL initialize its own identity keypair and Nebula keypair, start
a public claim listener, and wait for a provider. It MUST NOT generate a claim
code or print a claim URL during initialization. An operator SHALL mint a
single-use, time-limited claim code and URL only through an explicit claim-code
command.

#### Scenario: Lighthouse starts first

- **WHEN** an operator initializes a lighthouse
- **THEN** the lighthouse generates its keys, starts the claim listener, and
  reports that no claim URL exists

#### Scenario: Operator mints a claim code

- **WHEN** the operator runs the claim-code command
- **THEN** the lighthouse creates one active code with an expiry, prints the
  claim URL once, and stores only the code hash

#### Scenario: Claim code is single use

- **WHEN** a provider completes a claim with a code
- **THEN** the same code cannot be used by another provider

#### Scenario: Claim expires

- **WHEN** no provider claims the lighthouse before the code expires
- **THEN** the lighthouse rejects the expired code and requires a new claim code

#### Scenario: Claim code TTL is configurable

- **WHEN** the operator supplies a TTL to the claim-code command
- **THEN** the claim URL expires at that time and a later claim is rejected

### Requirement: Provider outbound claim

A provider SHALL claim a lighthouse by connecting outbound to the lighthouse's claim endpoint with the claim code. The lighthouse MUST NOT require the provider to accept an inbound connection, and the provider MUST NOT send private keys.

#### Scenario: Provider behind NAT claims a lighthouse

- **WHEN** a provider without a public address runs the lighthouse claim command
- **THEN** it connects outbound to the lighthouse, authenticates the code, and establishes the transfer tunnel

#### Scenario: Provider sends only public keys

- **WHEN** the provider claims a lighthouse
- **THEN** the provider receives the lighthouse's public keys and sends only its own public identity

#### Scenario: Invalid provider identity

- **WHEN** the provider cannot authenticate its claim
- **THEN** the lighthouse rejects the claim and does not establish a transfer port

### Requirement: Lighthouse public endpoint reporting

The lighthouse SHALL report, for each binding, its public Nebula underlay
address and the UDP port assigned to that binding during the claim. The provider
SHALL record both per registration and include them in agent state alongside the
transfer endpoint.

#### Scenario: Claim reports the underlay

- **WHEN** a lighthouse completes a claim
- **THEN** the provider records that binding's underlay address and UDP port and
  advertises them to agents

#### Scenario: Multiple bindings report distinct ports

- **WHEN** a lighthouse binds a second network
- **THEN** the second binding receives a different UDP port and reports its own
  underlay address

#### Scenario: Public address changes

- **WHEN** a lighthouse's public underlay address changes
- **THEN** the operator updates the lighthouse registration and the provider
  publishes the new underlay in state

### Requirement: Operator confirmation

A lighthouse SHALL accept a valid, unexpired, unused claim code without operator
confirmation by default. An operator MAY enable claim approval, in which case
the lighthouse SHALL expose the pending provider identity and control-plane
fingerprint and MUST wait for an explicit accept or reject decision.

#### Scenario: Valid claim is auto-accepted

- **WHEN** a provider presents a valid, unexpired, unused claim code and
  approval is not enabled
- **THEN** the lighthouse binds the provider immediately, allocates its transfer
  and UDP ports, and returns the binding details

#### Scenario: Operator approves the provider

- **WHEN** approval is enabled, the lighthouse displays a pending claiming
  provider, and the operator confirms
- **THEN** the claim completes and the provider receives the binding details

#### Scenario: Operator rejects the provider

- **WHEN** approval is enabled and the operator rejects the claim
- **THEN** the lighthouse closes the connection, discards the claim, and does
  not bind the provider

#### Scenario: Approval mode is opt-in

- **WHEN** approval is not enabled in the lighthouse configuration
- **THEN** pending claims are not created and accept or reject commands report
  that there is nothing to approve

### Requirement: Nebula identity provisioning

After a successful claim, the provider SHALL sign the lighthouse's Nebula
certificate for the selected network, assign overlay addresses and groups for
that binding, and send the CA bundle, blocklist, and configuration over the
binding's tunnel. The lighthouse MUST validate the configuration before starting
that binding's Nebula process.

#### Scenario: Lighthouse receives its certificate

- **WHEN** the provider provisions a binding
- **THEN** the lighthouse receives a signed certificate containing that
  binding's assigned overlay addresses and groups

#### Scenario: Each binding has a separate certificate

- **WHEN** one lighthouse binds two networks
- **THEN** each binding receives a certificate for its own network and CA
  bundle and uses a separate configuration directory

#### Scenario: Lighthouse config is validated

- **WHEN** the lighthouse receives a binding's configuration
- **THEN** it runs Nebula's config test and starts that binding's process only
  after validation succeeds

#### Scenario: Invalid configuration is rejected

- **WHEN** a binding's provisioned configuration fails validation
- **THEN** the lighthouse keeps waiting for a corrected configuration and
  reports the error to the provider

### Requirement: Reconnect persistence

After enrollment, the provider SHALL reconnect using its established identity
rather than the claim code. The lighthouse SHALL persist each binding's provider
association, transfer port, UDP port, Nebula key material, configuration,
certificate, cache, and invite table across restarts.

#### Scenario: Provider reconnects without a code

- **WHEN** a provider reconnects after a network interruption
- **THEN** the lighthouse recognizes its identity and restores that binding's
  transfer port without a new claim

#### Scenario: Lighthouse restarts

- **WHEN** the lighthouse process restarts
- **THEN** it restores every enrolled binding, transfer port, UDP port, and
  Nebula instance

#### Scenario: Reconnect is binding-scoped

- **WHEN** one provider reconnects or disconnects
- **THEN** the other bindings' tunnels, transfer ports, and Nebula instances
  remain available

### Requirement: Revocation

Either the provider or the lighthouse operator SHALL be able to revoke one
binding. Revocation MUST close that binding's transfer port, stop its Nebula
process, remove its provider association and cache, and leave other bindings
untouched. It MUST NOT create a replacement claim code.

#### Scenario: Provider revokes a lighthouse

- **WHEN** the provider revokes one lighthouse registration
- **THEN** the lighthouse closes that binding's transfer port and stops its
  Nebula instance

#### Scenario: Operator revokes a provider

- **WHEN** the lighthouse operator revokes a binding by ID or network name
- **THEN** only that binding is removed and the other bindings keep serving

#### Scenario: Revocation does not mint a claim URL

- **WHEN** a binding is revoked
- **THEN** no new claim code is generated and the operator must run the
  claim-code command to invite a replacement

### Requirement: Multiple lighthouse instances

A host SHALL be able to run multiple lighthouse instances for different providers or networks, each with its own keys, claim code, transfer port range, and Nebula instance.

#### Scenario: One host serves two providers

- **WHEN** an operator runs two lighthouse instances on one public host
- **THEN** each instance has distinct keys, ports, and Nebula configuration

#### Scenario: Instances fail independently

- **WHEN** one lighthouse instance fails
- **THEN** the other instances keep serving their providers

### Requirement: Lighthouse overlay exposure

A lighthouse SHALL start with no inbound overlay services except optional ICMP. The provider MUST NOT supply exposure rules for it.

#### Scenario: Default lighthouse exposes nothing

- **WHEN** a lighthouse starts after provisioning
- **THEN** its firewall drops all inbound overlay traffic except optional ICMP

#### Scenario: Provider attempts to add lighthouse exposure

- **WHEN** a provisioned lighthouse configuration contains an inbound service rule
- **THEN** the lighthouse rejects the rule and keeps the default deny policy

### Requirement: Nebula process ownership

The lighthouse SHALL use configured `nebula_start_command`,
`nebula_reload_command`, and `nebula_stop_command` when present. Otherwise it
SHALL supervise Nebula as a child when no systemd init is running, unless an
explicit `nebula_mode` or `--nebula-mode` setting selects child supervision.
It SHALL start Nebula only after configuration validation, reload it on
configuration updates, stop it on revocation and shutdown, and restart it
after an unexpected exit with backoff.

#### Scenario: Explicit commands take precedence

- **WHEN** the lighthouse has configured Nebula process commands
- **THEN** it runs those commands and does not start its own child process

#### Scenario: Systemd deployment without commands

- **WHEN** no Nebula process commands are configured, systemd is running, and
  no explicit supervision mode is set
- **THEN** the lighthouse does not start a child process and reports that the
  deployment unit is responsible for Nebula

#### Scenario: No external supervisor is available

- **WHEN** no Nebula process commands are configured and systemd is not running
- **THEN** the lighthouse starts Nebula as a child only after configuration
  validation succeeds

#### Scenario: Configuration update reloads the child

- **WHEN** the provider publishes a valid configuration update while the
  lighthouse supervises Nebula
- **THEN** the lighthouse signals the child to reload and restarts it if it
  exits

#### Scenario: Revocation stops the child

- **WHEN** either side revokes the lighthouse association
- **THEN** the supervised Nebula child is stopped before the association is
  removed

#### Scenario: Unexpected child exit is recovered

- **WHEN** the supervised Nebula process exits unexpectedly while provisioned
- **THEN** the lighthouse restarts it with increasing delay between attempts

#### Scenario: Shutdown stops the child

- **WHEN** the lighthouse process receives a termination signal
- **THEN** it stops the supervised Nebula child before exiting

### Requirement: Atomic configuration application

The lighthouse SHALL install a provisioned Nebula configuration atomically. A
running Nebula instance SHALL observe either the previous complete configuration
or the new complete configuration, never a partial write.

#### Scenario: Update does not expose a partial file

- **WHEN** a configuration update is applied while Nebula is running
- **THEN** Nebula reads a complete configuration at every reload point

#### Scenario: Invalid update keeps the previous configuration

- **WHEN** a provisioned configuration fails validation
- **THEN** the previous configuration remains installed and Nebula is not
  restarted with the invalid update

### Requirement: Multiple networks per lighthouse instance

A lighthouse SHALL be able to bind multiple providers and networks. Each binding
MUST have a distinct transfer port, UDP port, Nebula configuration directory,
Nebula process, state cache, invite table, and tunnel. A network ID MUST be bound
at most once per lighthouse instance.

#### Scenario: One instance serves two networks

- **WHEN** an operator claims the same lighthouse for a second network
- **THEN** the second binding receives its own transfer port, UDP port, Nebula
  instance, cache, and tunnel while the first binding keeps serving

#### Scenario: Same provider registers two networks

- **WHEN** one provider registers the same lighthouse for two of its networks
- **THEN** the lighthouse keeps two independent bindings and routes each
  provider tunnel by network

#### Scenario: Duplicate network is refused

- **WHEN** a claim would bind a network ID that is already bound on this
  lighthouse
- **THEN** the lighthouse rejects the claim without disturbing the existing
  binding

#### Scenario: One binding fails independently

- **WHEN** one binding's Nebula process or tunnel fails
- **THEN** the other bindings continue serving their networks

### Requirement: Per-binding Nebula supervision

The lighthouse SHALL supervise Nebula independently for each binding. Configured
start, reload, and stop commands SHALL receive the binding identity and the
binding configuration path. Stopping or failing one binding's Nebula process MUST
NOT stop another binding's process.

#### Scenario: Commands are binding-scoped

- **WHEN** a binding's Nebula start, reload, or stop command runs
- **THEN** it receives that binding's identity and configuration path

#### Scenario: One child exits

- **WHEN** one binding's Nebula process exits unexpectedly
- **THEN** only that binding's process is restarted

#### Scenario: Revocation stops one child

- **WHEN** one binding is revoked
- **THEN** its Nebula process is stopped and the other bindings' processes keep
  running
