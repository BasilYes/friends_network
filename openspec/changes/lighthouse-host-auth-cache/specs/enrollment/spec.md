# Spec Delta

## MODIFIED Requirements

### Requirement: Single-use invite redemption

The provider SHALL store only a hash of each invite token. An invite MUST be scoped to one network, expire after a configured time, and become unusable after a successful enrollment. The provider SHALL publish the invite hash and expiry to the network's lighthouses before the invite can be used there.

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

- **WHEN** a device presents an invite hash that the provider has not published to a lighthouse
- **THEN** the lighthouse refuses the enrollment connection

### Requirement: Enrollment through a transfer endpoint

The agent SHALL accept an invitation only through a lighthouse transfer endpoint. It SHALL present a signed `enroll` preamble containing the invite hash, encrypt the acceptance to the invite's one-time key, and never connect to the provider.

#### Scenario: Provider behind NAT enrolls a device

- **WHEN** a device redeems an invite for a provider that has no public inbound address
- **THEN** the agent connects to the lighthouse transfer endpoint, relays the encrypted acceptance, and receives the provider-signed initial state

#### Scenario: Lighthouse admits a published unexpired invite

- **WHEN** the agent presents a signed preamble with an invite hash that the provider published and that has not expired
- **THEN** the lighthouse relays the enrollment to the connected provider

#### Scenario: Lighthouse rejects an unknown or expired invite

- **WHEN** the agent presents a hash that is unpublished or expired
- **THEN** the lighthouse closes the connection before any provider request

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to the advertised lighthouse
- **THEN** the agent fails before consuming the token and reports the invitation as unavailable

#### Scenario: Endpoint failover during enrollment

- **WHEN** the first advertised transfer endpoint cannot relay enrollment
- **THEN** the agent tries the next advertised transfer endpoint before reporting failure

## ADDED Requirements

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

On successful enrollment the provider SHALL return the new host's initial encrypted state to the host and publish that state and the invite deletion to the network's lighthouses. On rejection it MUST NOT publish a host state.

#### Scenario: Successful enrollment publishes the initial state

- **WHEN** the provider accepts an enrollment
- **THEN** it returns the initial encrypted state, publishes the host entry, and deletes the invite

#### Scenario: Rejected enrollment publishes no host state

- **WHEN** the provider rejects an enrollment
- **THEN** no host state is published and the invite remains until expiry or explicit deletion

#### Scenario: Lost enrollment response is recoverable

- **WHEN** the provider accepted enrollment but the agent did not receive the response
- **THEN** the agent can retrieve its initial encrypted state from the lighthouse cache using its device key
