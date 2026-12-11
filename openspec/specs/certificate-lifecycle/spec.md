# certificate-lifecycle Specification

## Purpose

Defines host certificate renewal, CA rotation, revocation, and per-membership blocklists across independent providers.

## Requirements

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

### Requirement: Hot certificate reload

The agent SHALL apply a renewed certificate with a reload signal when the certificate's networks and curve match the running certificate. The agent MUST restart the instance when an address family or curve changes.

#### Scenario: Tunnel survives renewal

- **WHEN** a renewed certificate keeps the same addresses and curve
- **THEN** the agent reloads Nebula and existing tunnels remain established

#### Scenario: Address change requires restart

- **WHEN** a renewed certificate changes the overlay addresses
- **THEN** the agent restarts the Nebula instance and reports the interruption

### Requirement: Recoverable expiry

The provider SHALL be able to reissue a certificate for an already expired host and publish it without a new invite. The agent SHALL recover the instance when the renewal is published.

#### Scenario: Expired certificate is reissued

- **WHEN** an enrolled host's certificate has expired and the provider reissues it
- **THEN** the provider publishes the new state and the agent recovers without a new invite

#### Scenario: Recovery does not require a host request

- **WHEN** the provider decides to recover an expired certificate
- **THEN** it publishes the updated state without receiving a renewal request from the host

### Requirement: Staged CA rotation

The provider SHALL support generating a successor CA, distributing a trust bundle containing the old and new CA, signing renewed host certificates with the successor, and retiring the old CA only when no live host certificate depends on it.

#### Scenario: Trust bundle contains both CAs

- **WHEN** an administrator starts CA rotation
- **THEN** every agent in that network receives a trust bundle containing both the old and new CA certificates

#### Scenario: Old certificates remain valid

- **WHEN** a host has not yet renewed after CA rotation
- **THEN** its old-CA certificate continues to be accepted by peers that trust both CAs

#### Scenario: Retirement is blocked

- **WHEN** an administrator attempts to retire the old CA while a live host certificate is still signed by it
- **THEN** the provider refuses retirement and reports the dependent hosts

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

### Requirement: CA key protection

CA private keys SHALL be encrypted at rest with a master key that is not stored in the database. The provider MUST refuse to sign host certificates after the CA's expiry.

#### Scenario: Database leak does not expose CA keys

- **WHEN** an attacker obtains only the provider database
- **THEN** the CA private keys remain encrypted and unusable without the master key

#### Scenario: Expired CA cannot sign

- **WHEN** the CA's validity period has ended
- **THEN** the provider refuses new signatures and reports the expired CA

### Requirement: Expiry visibility

The provider and agent SHALL expose certificate expiry for every host and MUST warn before expiry using configurable thresholds.

#### Scenario: Expiry is visible

- **WHEN** an administrator lists hosts or the agent reports status
- **THEN** each host's certificate expiry is shown

#### Scenario: Expiry warning

- **WHEN** a certificate enters the warning window
- **THEN** the provider and agent emit a warning identifying the host and expiry

### Requirement: Lighthouse certificate lifecycle

A lighthouse SHALL receive and renew a Nebula host certificate from its provider like any other host. The provider SHALL deliver the renewed certificate and CA bundle over the established transfer tunnel, and the lighthouse MUST validate the configuration before reloading or restarting.

#### Scenario: Lighthouse renewal over the tunnel

- **WHEN** a lighthouse's certificate reaches the renewal threshold
- **THEN** the provider sends a renewed certificate over the tunnel and the lighthouse applies it without a new claim code

#### Scenario: Renewal failure is isolated

- **WHEN** the lighthouse rejects a renewed certificate or configuration
- **THEN** it keeps the last known good configuration and reports the failure without closing the transfer tunnel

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
