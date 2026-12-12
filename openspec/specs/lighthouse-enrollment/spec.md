# lighthouse-enrollment Specification

## Purpose

Defines the reverse enrollment flow for a lighthouse: the lighthouse starts first with a claim code and keys, then its provider connects outbound to claim it, establish the transfer tunnel, and provision its Nebula identity.

## Requirements

### Requirement: Lighthouse-initiated claim

A lighthouse SHALL initialize its own identity keypair and Nebula keypair, generate a single-use time-limited claim code, start a public claim listener, and print a claim URL or code before any provider connects.

#### Scenario: Lighthouse starts first

- **WHEN** an operator initializes a lighthouse
- **THEN** the lighthouse generates its keys and claim code and waits for a provider connection

#### Scenario: Claim code is single use

- **WHEN** a provider completes a claim with a code
- **THEN** the same code cannot be used by another provider

#### Scenario: Claim expires

- **WHEN** no provider claims the lighthouse before the code expires
- **THEN** the lighthouse rejects the expired code and requires a new claim code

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

The lighthouse SHALL report its public Nebula underlay address and fixed UDP port during the claim. The provider SHALL record them and include them in agent state alongside the transfer endpoint.

#### Scenario: Claim reports the underlay

- **WHEN** a lighthouse completes a claim
- **THEN** the provider records the underlay address and port and advertises them to agents

#### Scenario: Public address changes

- **WHEN** a lighthouse's public underlay address changes
- **THEN** the operator updates the lighthouse registration and the provider publishes the new underlay in state

### Requirement: Operator confirmation

The lighthouse operator SHALL see the claiming provider's identity and control-plane fingerprint and MUST confirm the claim before the lighthouse becomes usable.

#### Scenario: Operator approves the provider

- **WHEN** the lighthouse displays a claiming provider and the operator confirms
- **THEN** the claim completes and the provider receives the transfer endpoint

#### Scenario: Operator rejects the provider

- **WHEN** the operator rejects the claim
- **THEN** the lighthouse closes the connection and the claim code remains unusable or is discarded

### Requirement: Nebula identity provisioning

After a successful claim, the provider SHALL sign the lighthouse's Nebula certificate for the selected network, assign overlay addresses and groups, and send the CA bundle, blocklist, and lighthouse configuration over the tunnel. The lighthouse MUST validate the configuration before starting Nebula.

#### Scenario: Lighthouse receives its certificate

- **WHEN** the provider provisions the lighthouse
- **THEN** the lighthouse receives a signed certificate containing its assigned overlay addresses and groups

#### Scenario: Lighthouse config is validated

- **WHEN** the lighthouse receives its configuration
- **THEN** it runs Nebula's config test and starts only after validation succeeds

#### Scenario: Invalid configuration is rejected

- **WHEN** the provisioned configuration fails validation
- **THEN** the lighthouse keeps waiting for a corrected configuration and reports the error to the provider

### Requirement: Reconnect persistence

After enrollment, the provider SHALL reconnect using its established identity rather than the claim code. The lighthouse SHALL persist the provider association, transfer port, Nebula configuration, and certificate across restarts.

#### Scenario: Provider reconnects without a code

- **WHEN** a provider reconnects after a network interruption
- **THEN** the lighthouse recognizes its identity and restores the transfer port without a new claim

#### Scenario: Lighthouse restarts

- **WHEN** the lighthouse process restarts
- **THEN** it restores the enrolled provider, transfer port, and Nebula instance

### Requirement: Revocation

Either the provider or the lighthouse operator SHALL be able to revoke the lighthouse association. Revocation MUST close the transfer port, stop the Nebula instance, and remove the provider association.

#### Scenario: Provider revokes a lighthouse

- **WHEN** the provider revokes a registered lighthouse
- **THEN** the lighthouse closes the transfer port and stops its Nebula instance

#### Scenario: Operator revokes a provider

- **WHEN** the lighthouse operator revokes a provider
- **THEN** the provider's tunnel and transfer port are closed and future claims require a new code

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
