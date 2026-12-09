# federation Specification

## Purpose

Defines how independent providers and devices form a federated mesh without a central authority, including transfer-point reachability, invite-based trust, provider-scoped authority, and isolation between memberships.

## Requirements

### Requirement: Independent providers

A provider SHALL operate with its own CA, networks, administrators, and lighthouse registrations. Providers MUST NOT depend on a shared directory, global account service, or provider-to-provider API, and a provider MUST NOT require a public inbound address.

#### Scenario: Two providers operate without coordination

- **WHEN** Alice and Bob each run a provider with their own CA and lighthouses
- **THEN** neither provider needs to register with or contact the other for either network to function

#### Scenario: Provider behind NAT

- **WHEN** a provider runs at home without a public address or static IP
- **THEN** it connects outbound to its lighthouse and serves devices through the lighthouse transfer endpoint

### Requirement: Invite-based trust

Joining a network SHALL require an invite issued by that network's provider. The invite MUST carry the transfer endpoint list, provider identifier, provider control-plane fingerprint, network identifier, CA fingerprint, and a single-use token.

#### Scenario: Agent shows the trust anchor

- **WHEN** a device redeems an invite
- **THEN** the agent displays the provider name, network, CA fingerprint, control-plane fingerprint, and transfer endpoint before enrollment completes

#### Scenario: Mismatched control-plane fingerprint

- **WHEN** the provider presented through a transfer endpoint does not match the control-plane fingerprint in the invite
- **THEN** the agent refuses to enroll and reports the mismatch

#### Scenario: Mismatched CA fingerprint

- **WHEN** the CA fingerprint in the invite does not match the provider's CA
- **THEN** the agent refuses to enroll and reports the mismatch

### Requirement: Provider reachability through transfer points

A provider's device API SHALL be reachable through one or more public lighthouse transfer endpoints. The provider MUST connect outbound to each lighthouse, and an agent MUST be able to use any advertised endpoint without assuming the provider's IP address.

#### Scenario: Provider address changes

- **WHEN** a provider's public IP changes
- **THEN** it reconnects its existing transfer tunnel and agents continue using the same lighthouse endpoint

#### Scenario: Multiple transfer endpoints

- **WHEN** a provider advertises more than one lighthouse endpoint
- **THEN** the agent tries the endpoints in order and uses the first one that reaches the provider

#### Scenario: Provider offline

- **WHEN** no transfer endpoint can reach the provider
- **THEN** the agent keeps its last known good configuration and reports the provider as unreachable

### Requirement: Lighthouse trust boundary

A lighthouse SHALL act as a transport for control-plane traffic and MUST NOT terminate or replace the provider's control-plane TLS. The lighthouse can deny or delay traffic, but it MUST NOT be able to forge provider responses.

#### Scenario: Lighthouse cannot impersonate the provider

- **WHEN** a lighthouse forwards a connection to a provider
- **THEN** the agent verifies the provider's pinned control-plane certificate and rejects a certificate that does not match

#### Scenario: Lighthouse sees only metadata

- **WHEN** an agent and provider exchange control-plane traffic through a lighthouse
- **THEN** the lighthouse forwards encrypted bytes and cannot read enrollment tokens or state contents

### Requirement: Multi-provider membership

A device SHALL be able to hold simultaneous memberships in multiple independent providers and networks. Each membership MUST have its own CA, host certificate, overlay addresses, Nebula instance, transfer endpoint, and lifecycle.

#### Scenario: One device joins two providers

- **WHEN** a device accepts invites from two providers
- **THEN** the agent creates two independent Nebula instances with separate certificates, CAs, overlay addresses, and transfer endpoints

### Requirement: Provider-scoped authority

A provider SHALL control only its network's identity, groups, overlay addresses, lighthouses, and blocklist. A provider MUST NOT set local file paths, TUN devices, listen ports, firewall exposure, DNS, unsafe routes, or hooks, and MUST NOT read another provider's memberships.

#### Scenario: Provider attempts local configuration

- **WHEN** a provider state includes a firewall rule, file path, TUN device, or hook
- **THEN** the agent rejects those fields and applies only the network-scoped fields

#### Scenario: Provider cannot affect another membership

- **WHEN** a provider changes, revokes, or loses connectivity for its membership
- **THEN** the device's memberships with other providers continue to operate

### Requirement: Independent lifecycle

An outage, CA rotation, certificate renewal, or revocation at one provider or lighthouse SHALL NOT stop or invalidate memberships at other providers, and an existing Nebula tunnel MUST NOT depend on the provider's transfer tunnel staying connected.

#### Scenario: Provider or lighthouse outage is isolated

- **WHEN** one provider or one lighthouse is unreachable for an extended period
- **THEN** existing Nebula tunnels and the other memberships keep running, and only enrollment and renewal for the affected provider pause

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
- **THEN** the agent distinguishes them by provider identifier and control-plane fingerprint
