# Spec Delta

## Purpose

Defines the provider server's initialization, networks, CAs, invitations, host inventory, lighthouse configuration, audit, authentication, and API versioning.

## ADDED Requirements

### Requirement: Provider initialization

The provider SHALL initialize a stable provider identifier, administrator credentials, a master key, a database, and an HTTPS-only administration endpoint.

#### Scenario: Initialization creates provider identity

- **WHEN** an administrator initializes a provider
- **THEN** the provider creates a stable identifier, admin credentials, master key, and database

#### Scenario: Cleartext public binding is refused

- **WHEN** the provider is configured to bind a public address without TLS
- **THEN** it refuses to start unless explicitly overridden

### Requirement: Network management

An administrator SHALL be able to create, list, and delete networks. A network MUST have dual-stack prefixes, a groups catalog, and a lighthouse endpoint, and MUST NOT be deleted while active hosts exist.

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

### Requirement: Invitations

An administrator SHALL be able to create, list, and revoke invites. An invite MUST identify a network, SHALL support an optional proposed host name and groups, MUST have a configurable expiry, and MUST become unusable after enrollment.

#### Scenario: Invite creation

- **WHEN** an administrator creates an invite
- **THEN** the provider returns a URL and token that can be used once

#### Scenario: Revoke unused invite

- **WHEN** an administrator revokes an unused invite
- **THEN** the token can no longer be redeemed

### Requirement: Host inventory

The provider SHALL list devices and hosts with their groups, overlay addresses, certificate expiry, last-seen time, applied revision, and status. An administrator SHALL be able to revoke a host and change its groups by reissuing its certificate.

#### Scenario: Group change reissues certificate

- **WHEN** an administrator changes a host's groups
- **THEN** the provider signs a new certificate with the new groups and the agent applies it

#### Scenario: Revoke a host

- **WHEN** an administrator revokes a host
- **THEN** the provider marks it revoked and includes its fingerprint in the network blocklist

### Requirement: Lighthouse configuration

The provider SHALL generate a deployable lighthouse configuration per network with a fixed listen port, the network CA and certificate, lighthouse mode enabled, and no overlay services.

#### Scenario: Generated lighthouse config validates

- **WHEN** an administrator generates a lighthouse configuration
- **THEN** it passes Nebula's config test and contains the network's CA, certificate, and fixed port

#### Scenario: One lighthouse per network

- **WHEN** a network has multiple lighthouses
- **THEN** the provider can generate one configuration per lighthouse with distinct ports or hosts

### Requirement: Audit

The provider SHALL record administrative logins, network changes, CA operations, invite creation and redemption, enrollments, renewals, and revocations with actor, time, and target. Audit records MUST NOT contain private keys.

#### Scenario: Enrollment is audited

- **WHEN** a device enrolls
- **THEN** an audit entry records the device, network, invite, time, and result

#### Scenario: No private keys in audit

- **WHEN** an audit record is written
- **THEN** it contains no private key material

### Requirement: Authentication and rate limiting

The administration UI and API SHALL require authentication, support session revocation, and apply rate limits to login and enrollment endpoints. The provider MUST NOT offer public self-registration.

#### Scenario: Unauthenticated access is rejected

- **WHEN** a request reaches an administrative endpoint without a valid session or API key
- **THEN** the provider rejects it

#### Scenario: Enrollment rate limit

- **WHEN** enrollment attempts exceed the configured rate
- **THEN** the provider rejects further attempts temporarily

### Requirement: API versioning

The provider SHALL expose an API version in invites and state. It MUST reject an incompatible agent with an actionable error that identifies the supported version.

#### Scenario: Incompatible agent is rejected

- **WHEN** an agent using an unsupported API version enrolls or polls
- **THEN** the provider returns an error naming the supported version
