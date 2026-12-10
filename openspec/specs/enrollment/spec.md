# enrollment Specification

## Purpose

Defines how a device proves possession of its keys, redeems an invitation through a lighthouse relay, and obtains a host certificate and network state from the provider's encrypted initial state.

## Requirements

### Requirement: Single-use invite redemption

The provider SHALL store only a hash of each invite token. An invite MUST be scoped to one network, expire after a configured time, and become unusable after a successful enrollment.

#### Scenario: Valid invite is consumed

- **WHEN** a device redeems an unexpired, unused invite
- **THEN** the provider issues credentials and marks the invite used

#### Scenario: Reused invite is rejected

- **WHEN** a second device attempts to redeem an already used invite
- **THEN** the provider rejects the request without issuing a certificate

#### Scenario: Expired invite is rejected

- **WHEN** a device redeems an invite after its expiry
- **THEN** the provider rejects the request and reports the expiry

### Requirement: Public-key-only enrollment

The device SHALL generate its own API keypair and Nebula keypair. The enrollment request MUST contain public keys only, and the provider MUST NOT receive any private key.

#### Scenario: Enrollment contains no private key

- **WHEN** the agent builds an enrollment request
- **THEN** the request contains only public keys and device metadata

#### Scenario: Certificate binds the device key

- **WHEN** the provider issues a host certificate
- **THEN** the certificate binds the Nebula public key supplied by the device

### Requirement: Device identity

A device SHALL be identified by an Ed25519 API public key. A provider SHALL deduplicate devices by that key so that a second invite can add a membership to an existing device.

#### Scenario: Second membership uses the existing device

- **WHEN** an already enrolled device redeems an invite for another network on the same provider
- **THEN** the provider adds a host membership to the existing device record

### Requirement: Enrollment through a transfer endpoint

The agent SHALL reach the provider through a lighthouse transfer endpoint, verify the provider's pinned control-plane certificate, and complete enrollment without requiring an inbound connection to the provider.

#### Scenario: Provider behind NAT enrolls a device

- **WHEN** a device redeems an invite for a provider that has no public inbound address
- **THEN** the agent connects to the lighthouse transfer endpoint, verifies the provider pin, and completes enrollment through the tunnel

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to any advertised transfer endpoint
- **THEN** the agent fails before consuming the token and reports the provider as unreachable

#### Scenario: Endpoint failover during enrollment

- **WHEN** the first advertised transfer endpoint cannot reach the provider
- **THEN** the agent tries the next endpoint before reporting failure

### Requirement: Host certificate issuance

On successful enrollment, the provider SHALL assign overlay addresses and groups, sign a Nebula certificate v2 with the network CA, and return the certificate, CA bundle, blocklist, lighthouses, transfer endpoints, groups catalog, and state revision.

#### Scenario: Certificate contains assigned identity

- **WHEN** enrollment succeeds
- **THEN** the returned certificate contains the assigned dual-stack addresses and the approved groups

#### Scenario: Invalid request produces no certificate

- **WHEN** the token, public key, or requested network is invalid
- **THEN** the provider returns an error and does not sign a certificate

### Requirement: Local conflict reporting

The enrollment request SHALL include the device's existing overlay prefixes and conflicting local routes. The provider SHALL use that information to avoid issuing an IPv4 address that conflicts, for example by issuing an IPv6-only certificate.

#### Scenario: IPv4 conflict produces an IPv6-only certificate

- **WHEN** the device reports a local route that overlaps the network's IPv4 prefix
- **THEN** the provider issues a certificate with only the IPv6 address for that device

### Requirement: Enrollment confirmation

The agent SHALL show the provider, network, CA fingerprint, control-plane fingerprint, transfer endpoint, assigned addresses, and groups before completing enrollment. Interactive enrollment MUST require confirmation; non-interactive enrollment MUST require expected fingerprints.

#### Scenario: Interactive confirmation

- **WHEN** a user runs enrollment interactively
- **THEN** the agent displays the enrollment details and waits for confirmation

#### Scenario: Non-interactive fingerprint mismatch

- **WHEN** a non-interactive enrollment supplies an expected control-plane or CA fingerprint that does not match
- **THEN** the agent aborts before sending the token
