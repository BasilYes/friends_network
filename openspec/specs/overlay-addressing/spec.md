# overlay-addressing Specification

## Purpose

Defines dual-stack overlay address allocation, Nebula certificate v2 usage, lighthouse mapping, and conflict detection for independent federated networks.

## Requirements

### Requirement: Dual-stack network prefixes

Each network SHALL have an IPv6 ULA prefix and an IPv4 prefix. Host certificates MUST use Nebula certificate version 2 and MUST include the addresses assigned from those prefixes.

#### Scenario: Dual-stack certificate

- **WHEN** a dual-stack device enrolls
- **THEN** its certificate contains one IPv6 address and one IPv4 address from the network prefixes

#### Scenario: IPv6-only certificate

- **WHEN** a device cannot use the network's IPv4 prefix due to a conflict
- **THEN** its certificate contains only an IPv6 address from the network prefix

### Requirement: Random prefix generation

The provider SHALL generate a random IPv6 ULA prefix inside `fd00::/8` and a random IPv4 prefix inside `10.0.0.0/8` when creating a network. The system MUST NOT use a fixed global default such as `10.42.0.0/24` for every network or generate prefixes from public address space.

#### Scenario: Independent networks get distinct prefixes

- **WHEN** two providers create networks independently
- **THEN** their IPv6 and IPv4 prefixes are generated independently and are not derived from a shared fixed default

#### Scenario: Generated prefixes stay private

- **WHEN** the provider creates a network
- **THEN** its IPv6 prefix is inside `fd00::/8` and its IPv4 prefix is inside `10.0.0.0/8`

### Requirement: Address validation

The agent SHALL reject a membership whose certificate addresses or lighthouse addresses fall outside the prefixes declared by that provider.

#### Scenario: Out-of-prefix address is rejected

- **WHEN** a provider state contains an overlay or lighthouse address outside its declared prefixes
- **THEN** the agent refuses to apply that membership and reports the invalid address

### Requirement: Conflict detection

Before applying a membership, the agent SHALL detect overlaps between its prefixes and every other membership and with local routes. The agent MUST refuse a conflicting membership and report the conflicting prefix and owner.

#### Scenario: Membership-to-membership conflict

- **WHEN** a new membership's prefix overlaps an existing membership's prefix
- **THEN** the agent refuses the new membership and names both networks

#### Scenario: Local route conflict

- **WHEN** a membership's prefix overlaps a local interface route
- **THEN** the agent refuses the membership and identifies the local route

### Requirement: Lighthouse overlay mapping

The agent SHALL render static host map entries and lighthouse hosts for every assigned address family using the provider-assigned overlay addresses and the lighthouse's public underlay address. The provider's transfer endpoint MUST NOT be treated as an overlay route.

#### Scenario: Dual-stack lighthouse mapping

- **WHEN** a lighthouse has both IPv4 and IPv6 overlay addresses
- **THEN** the agent renders both addresses in the static host map and lighthouse host list

#### Scenario: Provider behind NAT has no overlay route

- **WHEN** a provider has no overlay address and uses a transfer endpoint
- **THEN** the agent reaches the provider through the transfer endpoint and does not add an overlay route for the provider

#### Scenario: Dynamic client port

- **WHEN** a non-lighthouse instance starts
- **THEN** the agent configures a dynamic listen port to avoid conflicts with other memberships
