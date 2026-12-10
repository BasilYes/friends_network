# Spec Delta

## MODIFIED Requirements

### Requirement: Automatic host renewal

The provider SHALL renew a host certificate when it has 50 percent or less of its lifetime remaining and publish the updated encrypted state to the network's lighthouses. The agent SHALL apply the newer cached revision and MUST NOT request renewal from the provider.

#### Scenario: Renewal at threshold

- **WHEN** a host certificate reaches 50 percent of its lifetime
- **THEN** the provider reissues the certificate and publishes the updated encrypted state

#### Scenario: No early renewal

- **WHEN** a host certificate has more than 50 percent of its lifetime remaining
- **THEN** the provider does not publish a renewal

#### Scenario: Renewal through a transfer endpoint

- **WHEN** a renewal is published and the host reaches the provider only through a lighthouse
- **THEN** the agent applies the renewed state from the lighthouse cache without a renewal request

#### Scenario: Renewal does not require a host request

- **WHEN** the renewal threshold is reached
- **THEN** the provider publishes the renewal without waiting for the host to ask

### Requirement: Recoverable expiry

The provider SHALL be able to reissue a certificate for an already expired host and publish it without a new invite. The agent SHALL recover the instance when the renewal is published.

#### Scenario: Expired certificate is reissued

- **WHEN** an enrolled host's certificate has expired and the provider reissues it
- **THEN** the provider publishes the new state and the agent recovers without a new invite

#### Scenario: Recovery does not require a host request

- **WHEN** the provider decides to recover an expired certificate
- **THEN** it publishes the updated state without receiving a renewal request from the host

### Requirement: Revocation and blocklist

The provider SHALL revoke a host by certificate fingerprint. A revoked fingerprint MUST appear in the blocklist for that membership only, and the agent MUST apply it to that membership's Nebula instance. The provider SHALL delete the revoked host's cached state entry and publish updated state to every host whose blocklist changed.

#### Scenario: Revocation is scoped

- **WHEN** a host is revoked on one provider
- **THEN** that provider's blocklist contains the fingerprint and the device's other memberships are unchanged

#### Scenario: Revoked host is rejected

- **WHEN** a revoked host attempts a handshake with a peer that has applied the blocklist
- **THEN** the peer rejects the handshake

#### Scenario: Revoked host loses its cached entry

- **WHEN** a host is revoked
- **THEN** the provider deletes its cached state entry and the lighthouse refuses its state requests

#### Scenario: Other hosts receive the updated blocklist

- **WHEN** a host is revoked
- **THEN** the provider publishes updated cached state containing the new blocklist for the remaining hosts

## ADDED Requirements

### Requirement: Cached state refresh after lifecycle changes

The provider SHALL publish updated per-host cached state after renewal, group changes, CA rotation, and any network-wide lifecycle change, and the agent SHALL apply the newer cached revision.

#### Scenario: Renewal refreshes the cached state

- **WHEN** a host certificate is renewed
- **THEN** the provider publishes the host's updated encrypted state with the new certificate and revision

#### Scenario: Group change refreshes the cached state

- **WHEN** an administrator changes a host's groups and reissues its certificate
- **THEN** the provider publishes the host's updated encrypted state

#### Scenario: CA rotation refreshes every host

- **WHEN** the provider rotates the CA and starts a trust-bundle rollover
- **THEN** it publishes updated state containing the new trust bundle for every host in the network

#### Scenario: Agent applies the refreshed cached revision

- **WHEN** the agent retrieves a cached state with a newer revision
- **THEN** it validates and applies it using the normal reload or restart rules
