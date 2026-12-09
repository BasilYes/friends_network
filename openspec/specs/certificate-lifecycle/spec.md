# certificate-lifecycle Specification

## Purpose

Defines host certificate renewal, CA rotation, revocation, and per-membership blocklists across independent providers.

## Requirements

### Requirement: Automatic host renewal

The agent SHALL request renewal when a host certificate has 50 percent or less of its lifetime remaining. The provider SHALL re-sign the same public key with the same identity, addresses, and groups unless an administrator changed them, using a validity period capped by the CA expiry.

#### Scenario: Renewal at threshold

- **WHEN** a host certificate reaches 50 percent of its lifetime
- **THEN** the agent requests renewal and the provider returns a new certificate for the same public key

#### Scenario: No early renewal

- **WHEN** a host certificate has more than 50 percent of its lifetime remaining
- **THEN** the agent does not request renewal

#### Scenario: Renewal through a transfer endpoint

- **WHEN** a host certificate is due for renewal and the provider is reachable only through a lighthouse
- **THEN** the agent renews through the transfer endpoint and applies the new certificate without a new invite

### Requirement: Hot certificate reload

The agent SHALL apply a renewed certificate with a reload signal when the certificate's networks and curve match the running certificate. The agent MUST restart the instance when an address family or curve changes.

#### Scenario: Tunnel survives renewal

- **WHEN** a renewed certificate keeps the same addresses and curve
- **THEN** the agent reloads Nebula and existing tunnels remain established

#### Scenario: Address change requires restart

- **WHEN** a renewed certificate changes the overlay addresses
- **THEN** the agent restarts the Nebula instance and reports the interruption

### Requirement: Recoverable expiry

The provider SHALL allow a device with a valid API key to obtain a new host certificate after the previous certificate expired. Expiry of a host certificate MUST NOT require a new invite.

#### Scenario: Expired certificate is reissued

- **WHEN** an enrolled device with a valid API key presents an expired certificate state
- **THEN** the provider issues a new host certificate and the instance recovers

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

The provider SHALL revoke a host by certificate fingerprint. A revoked fingerprint MUST appear in the blocklist for that membership only, and the agent MUST apply it to that membership's Nebula instance.

#### Scenario: Revocation is scoped

- **WHEN** a host is revoked on one provider
- **THEN** that provider's blocklist contains the fingerprint and the device's other memberships are unchanged

#### Scenario: Revoked host is rejected

- **WHEN** a revoked host attempts a handshake with a peer that has applied the blocklist
- **THEN** the peer rejects the handshake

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
