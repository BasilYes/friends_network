# provider-control-plane Specification

## Purpose

Defines the provider server's local-first initialization, control-plane identity, outbound lighthouse tunnels, publish-only state and invite relay, networks, CAs, invitations, host inventory, lighthouse provisioning, audit, administration authentication, and API versioning.

## Requirements

### Requirement: Provider initialization

The provider SHALL initialize a stable provider identifier, administrator credentials, a master key, a control-plane key and certificate with a stable fingerprint, a database, and a loopback-only administration endpoint. The provider MUST NOT require a public inbound address.

#### Scenario: Initialization creates provider identity

- **WHEN** an administrator initializes a provider
- **THEN** the provider creates a stable identifier, admin credentials, master key, control-plane fingerprint, and database

#### Scenario: Provider starts behind NAT

- **WHEN** the provider starts without a public address
- **THEN** it binds administration to loopback and connects outbound to any registered lighthouse

### Requirement: Control-plane identity pinning

The provider SHALL expose a stable control-plane fingerprint in invites and state. An agent MUST verify the provider's presented control-plane certificate against that fingerprint before sending credentials or state.

#### Scenario: Fingerprint is published

- **WHEN** an administrator creates an invite
- **THEN** the invite contains the provider's control-plane fingerprint

#### Scenario: Wrong provider is rejected

- **WHEN** a transfer endpoint presents a control-plane certificate that does not match the invite
- **THEN** the agent aborts enrollment

#### Scenario: Identity rotation is explicit

- **WHEN** an administrator rotates the control-plane identity
- **THEN** existing invites are invalidated and the new fingerprint must be distributed through a trusted channel

### Requirement: Network management

An administrator SHALL be able to create, list, and delete networks. A network MUST have dual-stack prefixes and a groups catalog. It MUST have at least one registered lighthouse before any invite is issued, and MUST NOT be deleted while active hosts exist.

#### Scenario: Create a network

- **WHEN** an administrator creates a network
- **THEN** the provider generates prefixes, a CA, and a groups catalog

#### Scenario: Delete is blocked

- **WHEN** an administrator attempts to delete a network with active hosts
- **THEN** the provider refuses and lists the dependent hosts

### Requirement: CA management

The provider SHALL create one CA per network, encrypt its private key, expose its fingerprint, support creating a successor, and support retiring a predecessor only when no live host certificate depends on it.

#### Scenario: CA fingerprint is visible

- **WHEN** an administrator views a network
- **THEN** the active CA fingerprint is displayed

#### Scenario: Successor rotation

- **WHEN** an administrator rotates a network CA
- **THEN** the provider creates a successor and includes both CAs in the trust bundle

### Requirement: Lighthouse registration

An administrator SHALL be able to claim a lighthouse for a network by presenting its one-time claim code. The provider MUST connect outbound to the lighthouse, authenticate the claim, establish a transfer tunnel, register a public transfer endpoint, and record the lighthouse's public Nebula underlay address for that network.

#### Scenario: Claim a lighthouse

- **WHEN** an administrator runs the lighthouse claim command with a valid code
- **THEN** the provider connects to the lighthouse, establishes the tunnel, and records the transfer endpoint

#### Scenario: Invalid or expired claim

- **WHEN** the claim code is invalid, expired, or already used
- **THEN** the provider refuses the claim and reports the reason

#### Scenario: Multiple lighthouses

- **WHEN** a provider registers more than one lighthouse
- **THEN** it records one transfer endpoint per lighthouse and advertises the list to agents

### Requirement: Outbound transfer tunnels

The provider SHALL connect outbound to each registered lighthouse and MUST NOT require the lighthouse to connect inbound to the provider. The provider SHALL keep the transfer endpoint stable across provider IP changes and reconnects.

#### Scenario: Provider reconnects after an address change

- **WHEN** the provider's public IP changes
- **THEN** it reconnects the outbound tunnel and the lighthouse restores the same public transfer port

#### Scenario: Lighthouse restarts

- **WHEN** a lighthouse restarts
- **THEN** the provider reconnects and the transfer mapping is restored without changing the invite

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to a lighthouse
- **THEN** the lighthouse rejects or closes transfer connections and the provider's existing Nebula tunnels are unaffected

### Requirement: Invitations

An administrator SHALL be able to create, list, and revoke invites. An invite MUST identify a network and MUST carry the transfer endpoint list, provider identifier, control-plane fingerprint, CA fingerprint, and a single-use token. It SHALL support an optional proposed host name and groups and MUST have a configurable expiry.

#### Scenario: Invite creation

- **WHEN** an administrator creates an invite
- **THEN** the provider returns a URL and token containing the transfer endpoint list and fingerprints

#### Scenario: Revoke unused invite

- **WHEN** an administrator revokes an unused invite
- **THEN** the token can no longer be redeemed

### Requirement: Host inventory

The provider SHALL list devices and hosts with their groups, overlay addresses, certificate expiry, last-seen time, applied revision, transfer endpoint in use, and status. An administrator SHALL be able to revoke a host and change its groups by reissuing its certificate.

#### Scenario: Group change reissues certificate

- **WHEN** an administrator changes a host's groups
- **THEN** the provider signs a new certificate with the new groups and the agent applies it

#### Scenario: Revoke a host

- **WHEN** an administrator revokes a host
- **THEN** the provider marks it revoked and includes its fingerprint in the network blocklist

### Requirement: Lighthouse provisioning

The provider SHALL sign the claimed lighthouse's Nebula certificate for the selected network, assign its overlay addresses and groups, and send the CA bundle, lighthouse configuration, and blocklist over the established transfer tunnel. The lighthouse MUST validate the configuration before starting Nebula.

#### Scenario: Lighthouse receives its network identity

- **WHEN** a provider claims a lighthouse
- **THEN** the provider signs the lighthouse certificate and sends a configuration with a fixed listen port and lighthouse mode enabled

#### Scenario: Invalid lighthouse configuration

- **WHEN** the provisioned configuration fails Nebula's config test on the lighthouse
- **THEN** the lighthouse refuses to start the instance and reports the validation error to the provider

### Requirement: Audit

The provider SHALL record administrative logins, network changes, CA operations, invite creation and redemption, enrollments, renewals, revocations, and lighthouse claims with actor, time, and target. Audit records MUST NOT contain private keys.

#### Scenario: Enrollment is audited

- **WHEN** a device enrolls
- **THEN** an audit entry records the device, network, invite, time, and result

#### Scenario: Lighthouse claim is audited

- **WHEN** a lighthouse is claimed
- **THEN** an audit entry records the provider, lighthouse identity, transfer endpoint, and result

#### Scenario: No private keys in audit

- **WHEN** an audit record is written
- **THEN** it contains no private key material

### Requirement: Authentication and rate limiting

The administration UI and API SHALL be loopback-only and require authentication, support session revocation, and apply rate limits to login and enrollment endpoints. The device API SHALL be reachable through a transfer endpoint, but the administration UI MUST NOT be reachable through that endpoint. The provider MUST NOT offer public self-registration.

#### Scenario: Unauthenticated access is rejected

- **WHEN** a request reaches an administrative endpoint without a valid session or API key
- **THEN** the provider rejects it

#### Scenario: Admin UI is not exposed through transfer

- **WHEN** an agent or attacker connects to the public transfer endpoint
- **THEN** only the device API is reachable and administrative paths are unavailable

#### Scenario: Enrollment rate limit

- **WHEN** enrollment attempts exceed the configured rate
- **THEN** the provider rejects further attempts temporarily

### Requirement: API versioning

The provider SHALL expose an API version in invites, state, and transfer endpoint responses. It MUST reject an incompatible agent with an actionable error that identifies the supported version.

#### Scenario: Incompatible agent is rejected

- **WHEN** an agent using an unsupported API version enrolls or polls
- **THEN** the provider returns an error naming the supported version
