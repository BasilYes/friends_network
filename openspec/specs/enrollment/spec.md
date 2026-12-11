# enrollment Specification

## Purpose

Defines how a device proves possession of its keys, redeems an invitation through a lighthouse relay, and obtains a host certificate and network state from the provider's encrypted initial state.

## Requirements

### Requirement: Single-use invite redemption

The provider SHALL store only a hash of each invite token. An invite MUST be scoped to one network and one designated lighthouse, expire after a configured time, and become unusable after a successful enrollment. The provider SHALL publish the invite hash and expiry only to the designated lighthouse before the invite can be used there.

#### Scenario: Valid invite is consumed

- **WHEN** a device redeems an unexpired, unused invite
- **THEN** the provider issues credentials and marks the invite used

#### Scenario: Reused invite is rejected

- **WHEN** a second device attempts to redeem an already used invite
- **THEN** the provider rejects the request without issuing a certificate

#### Scenario: Expired invite is rejected

- **WHEN** a device redeems an invite after its expiry
- **THEN** the provider rejects the request and reports the expiry

#### Scenario: Lighthouse receives only the invite hash

- **WHEN** an invite is published to a lighthouse
- **THEN** the lighthouse receives the token hash and expiry, never the raw token

#### Scenario: Unpublished invite is not admitted

- **WHEN** a device presents an invite hash at a lighthouse other than the designated one
- **THEN** the lighthouse refuses the enrollment connection because it has not published that hash

#### Scenario: Invite targets one lighthouse

- **WHEN** an administrator creates an invite
- **THEN** the invite names exactly one registered lighthouse and carries only that transfer endpoint

### Requirement: Enrollment through a designated lighthouse

The agent SHALL accept an invitation only through the single lighthouse carried in the invite. It SHALL present a signed `enroll` preamble containing the invite hash, encrypt the acceptance to the invite's one-time key, and never connect to the provider.

#### Scenario: Provider behind NAT enrolls a device

- **WHEN** a device redeems an invite for a provider that has no public inbound address
- **THEN** the agent connects to the designated lighthouse, relays the encrypted acceptance, and receives the provider-signed initial state

#### Scenario: Lighthouse admits a published unexpired invite

- **WHEN** the agent presents a signed preamble with an invite hash that the designated lighthouse published and that has not expired
- **THEN** the lighthouse relays the enrollment to the connected provider

#### Scenario: Lighthouse rejects an unknown or expired invite

- **WHEN** the agent presents a hash that is unpublished or expired
- **THEN** the lighthouse closes the connection before any provider request

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to the designated lighthouse
- **THEN** the agent fails before consuming the token and reports the invitation as unavailable

#### Scenario: Enrollment does not fail over

- **WHEN** the designated lighthouse cannot relay enrollment
- **THEN** the agent reports failure without trying a different lighthouse, because the invite is scoped to that endpoint

### Requirement: Per-invite acceptance encryption

The provider SHALL generate a fresh X25519 encryption keypair for each invite. The invite SHALL carry the public key, the provider MUST retain the private key encrypted until the invite is consumed, revoked, or expired, and the host SHALL encrypt the invitation acceptance to that key.

#### Scenario: Invite carries a one-time public key

- **WHEN** an administrator creates an invite
- **THEN** the invite payload contains a fresh per-invite public encryption key

#### Scenario: Provider retains the private key until the invite ends

- **WHEN** an invite is valid
- **THEN** the provider can decrypt its acceptance using the stored encrypted private key

#### Scenario: Key is discarded after use or expiry

- **WHEN** an invite is consumed, revoked, or expires
- **THEN** the provider clears the private key and cannot decrypt further acceptances for that invite

#### Scenario: Lighthouse cannot read the acceptance

- **WHEN** the host sends the encrypted acceptance through the lighthouse
- **THEN** the lighthouse relays ciphertext and cannot read the raw token or device keys

### Requirement: Initial enrollment state publication

On successful enrollment the provider SHALL return the new host's initial encrypted state to the host and publish that state to the network's lighthouses. It SHALL delete the invite only from the designated lighthouse. On rejection it MUST NOT publish a host state.

#### Scenario: Successful enrollment publishes the initial state

- **WHEN** the provider accepts an enrollment
- **THEN** it returns the initial encrypted state, publishes the host entry to the lighthouses, and deletes the invite from the designated lighthouse

#### Scenario: Rejected enrollment publishes no host state

- **WHEN** the provider rejects an enrollment
- **THEN** no host state is published and the invite remains until expiry or explicit deletion

#### Scenario: Lost enrollment response is recoverable

- **WHEN** the provider accepted enrollment but the agent did not receive the response
- **THEN** the agent can retrieve its initial encrypted state from the lighthouse cache using its device key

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
