# Spec Delta

## Purpose

Defines how independent providers and devices form a federated mesh without a central authority, including invite-based trust, provider-scoped authority, and isolation between memberships.

## ADDED Requirements

### Requirement: Independent providers

A provider SHALL operate with its own CA, networks, lighthouses, and administrator. Providers MUST NOT depend on a shared directory, global account service, or provider-to-provider API.

#### Scenario: Two providers operate without coordination

- **WHEN** Alice and Bob each run a provider with their own CA and lighthouses
- **THEN** neither provider needs to register with or contact the other for either network to function

### Requirement: Invite-based trust

Joining a network SHALL require an invite issued by that network's provider. The invite MUST carry the provider URL, provider identifier, network identifier, CA fingerprint, and a single-use token.

#### Scenario: Agent shows the trust anchor

- **WHEN** a device redeems an invite
- **THEN** the agent displays the provider name, network, and CA fingerprint before enrollment completes

#### Scenario: Mismatched CA fingerprint

- **WHEN** the CA fingerprint in the invite does not match the provider's CA
- **THEN** the agent refuses to enroll and reports the mismatch

### Requirement: Multi-provider membership

A device SHALL be able to hold simultaneous memberships in multiple independent providers and networks. Each membership MUST have its own CA, host certificate, overlay addresses, Nebula instance, and lifecycle.

#### Scenario: One device joins two providers

- **WHEN** a device accepts invites from two providers
- **THEN** the agent creates two independent Nebula instances with separate certificates, CAs, and overlay addresses

### Requirement: Provider-scoped authority

A provider SHALL control only its network's identity, groups, overlay addresses, lighthouses, and blocklist. A provider MUST NOT set local file paths, TUN devices, listen ports, firewall exposure, DNS, unsafe routes, or hooks, and MUST NOT read another provider's memberships.

#### Scenario: Provider attempts local configuration

- **WHEN** a provider state includes a firewall rule, file path, TUN device, or hook
- **THEN** the agent rejects those fields and applies only the network-scoped fields

#### Scenario: Provider cannot affect another membership

- **WHEN** a provider changes or revokes its membership
- **THEN** the device's memberships with other providers continue to operate

### Requirement: Independent lifecycle

An outage, CA rotation, certificate renewal, or revocation at one provider SHALL NOT stop or invalidate memberships at other providers.

#### Scenario: Provider outage is isolated

- **WHEN** one provider is unreachable for an extended period
- **THEN** the other memberships keep running and renewing on their own schedules

### Requirement: Device-owned exposure

The device owner SHALL decide what each membership exposes. Provider-supplied exposure hints MUST be advisory and MUST NOT be applied without the device owner's action.

#### Scenario: Hint is not automatically applied

- **WHEN** an invite or state contains an exposure hint
- **THEN** the agent records the hint without changing the device's exposure policy until the owner accepts it

### Requirement: No global identity

A device SHALL authenticate to each provider with a device key registered by that provider. The system MUST NOT require a global account or directory, and provider display names MUST NOT be treated as unique identities.

#### Scenario: Same device joins two providers

- **WHEN** a device enrolls with a second provider using the same device key
- **THEN** the second provider independently maps that key to a host without contacting the first provider

#### Scenario: Display name collision

- **WHEN** two providers use the same display name
- **THEN** the agent distinguishes them by provider identifier and CA fingerprint
