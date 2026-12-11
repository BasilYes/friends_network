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

The provider SHALL expose a stable control-plane fingerprint and public signing key in invites and state. An agent MUST verify cached state with the published signing key and confirm the provider fingerprint during enrollment; the host no longer uses a provider TLS pin.

#### Scenario: Fingerprint is published

- **WHEN** an administrator creates an invite
- **THEN** the invite contains the provider's control-plane fingerprint

#### Scenario: Signing key is published

- **WHEN** an administrator creates an invite
- **THEN** the invite contains the provider's control-plane public signing key

#### Scenario: Wrong provider is rejected

- **WHEN** a cached or enrollment response is not signed by the expected provider key
- **THEN** the agent rejects it

#### Scenario: Identity rotation is explicit

- **WHEN** an administrator rotates the control-plane identity
- **THEN** existing invites are invalidated and the new fingerprint and signing key must be distributed through a trusted channel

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

The provider SHALL connect outbound to each registered lighthouse and MUST NOT require the lighthouse to connect inbound. It SHALL connect on demand, remain connected to the designated lighthouse while its invitation is pending, and reconnect to publish state changes and renewals. The provider MUST NOT expose a device API listener.

#### Scenario: Provider reconnects after an address change

- **WHEN** the provider's public IP changes
- **THEN** it reconnects the outbound tunnel and the lighthouse restores the same public transfer port

#### Scenario: Lighthouse restarts

- **WHEN** a lighthouse restarts
- **THEN** the provider reconnects and publishes a full per-host snapshot without changing the invite

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to a lighthouse
- **THEN** the lighthouse serves cached state and refuses invitation enrollment until the provider reconnects

#### Scenario: Provider connects on demand

- **WHEN** an invite is created, a host state changes, or a renewal is due
- **THEN** the provider connects to the relevant lighthouses and publishes the update

#### Scenario: Provider remains connected while an invite is pending

- **WHEN** an invitation is valid
- **THEN** the provider keeps an outbound tunnel to that invitation's designated lighthouse so acceptance can be relayed

### Requirement: Invitations

An administrator SHALL be able to create, list, and revoke invites. An invite MUST identify a network and exactly one designated lighthouse, and MUST carry only that transfer endpoint, the provider identifier, control-plane fingerprint and signing key, CA fingerprint, a fresh per-invite encryption public key, and a single-use token. It SHALL support an optional proposed host name and groups and MUST have a configurable expiry.

#### Scenario: Invite creation

- **WHEN** an administrator creates an invite
- **THEN** the provider returns a URL and token containing the designated transfer endpoint, fingerprints, and per-invite encryption key

#### Scenario: Invite targets one lighthouse

- **WHEN** an invite is created for a network with multiple lighthouses
- **THEN** the invite records exactly one designated lighthouse and carries only its transfer endpoint

#### Scenario: Invite carries a one-time encryption key

- **WHEN** an invite is created
- **THEN** the provider generates and stores a fresh encryption keypair for that invite

#### Scenario: Revoke unused invite

- **WHEN** an administrator revokes an unused invite
- **THEN** the token can no longer be redeemed and its key material is cleared

### Requirement: Invite hash publication

The provider SHALL publish each usable invite's token hash and expiry only to the invitation's designated lighthouse, and SHALL delete it there on revocation, expiry, or successful enrollment.

#### Scenario: Invite hash is published before use

- **WHEN** an invite becomes usable
- **THEN** the provider has published its token hash and expiry to the designated lighthouse

#### Scenario: Other lighthouses do not receive the hash

- **WHEN** an invite is created for a network with multiple lighthouses
- **THEN** only the designated lighthouse receives the token hash

#### Scenario: Revocation deletes the published hash

- **WHEN** an administrator revokes an unused invite
- **THEN** the provider deletes its hash from the designated lighthouse

#### Scenario: Successful enrollment deletes the published hash

- **WHEN** an invite is consumed
- **THEN** the provider removes its hash from the lighthouses and publishes the new host's initial state

### Requirement: Invite acceptance relay handling

The provider SHALL accept an invitation-relay stream from the invitation's designated lighthouse, decrypt the acceptance with the invite's one-time private key, validate the token and device keys, and return the initial encrypted host state or a typed rejection.

#### Scenario: Encrypted acceptance is decrypted

- **WHEN** the provider receives an invitation-relay stream from the designated lighthouse
- **THEN** it decrypts the payload with the invite's private key and validates the token and device identity

#### Scenario: Initial state is returned

- **WHEN** the invitation is valid
- **THEN** the provider returns the new host's encrypted initial state and publishes it to the lighthouses

#### Scenario: Rejection is returned without a host state

- **WHEN** the invitation or request is invalid
- **THEN** the provider returns a rejection and publishes no host state

#### Scenario: Private key is discarded

- **WHEN** the invitation is consumed, revoked, or expires
- **THEN** the provider deletes the per-invite private key

### Requirement: Host inventory

The provider SHALL list devices and hosts with their groups, overlay addresses, certificate expiry, last-seen time, applied revision, and status. Last-seen and applied revision SHALL come from lighthouse observations, not host health reports. An administrator SHALL be able to revoke a host and change its groups by reissuing its certificate.

#### Scenario: Group change reissues certificate

- **WHEN** an administrator changes a host's groups
- **THEN** the provider signs a new certificate with the new groups and publishes the updated state

#### Scenario: Revoke a host

- **WHEN** an administrator revokes a host
- **THEN** the provider marks it revoked, deletes its cached entry, and includes its fingerprint in the network blocklist

#### Scenario: Lighthouse observation updates host status

- **WHEN** the lighthouse reports a successful state fetch
- **THEN** the provider records the observed last-seen time and applied revision without receiving health details

### Requirement: Per-host encrypted state publication

The provider SHALL publish provider-signed, host-encrypted per-host state over each network lighthouse tunnel. It SHALL send revisioned deltas during a live session and a full per-host resync after every tunnel connection, and MUST NOT publish a merged network state or state history.

#### Scenario: Delta update is published

- **WHEN** one host's state changes during a live tunnel
- **THEN** the provider publishes that host's encrypted entry with a newer revision

#### Scenario: Network-wide change publishes every affected host

- **WHEN** the blocklist, CA bundle, lighthouse list, or endpoint list changes
- **THEN** the provider publishes updated entries for every host whose state changed

#### Scenario: Reconnect publishes a per-host resync

- **WHEN** the provider connects or reconnects to a lighthouse
- **THEN** it publishes the current per-host entries and the pending invites targeting that lighthouse so the cache converges

#### Scenario: Revocation deletes the host entry

- **WHEN** a host is revoked
- **THEN** the provider deletes its cached entry and publishes the updated blocklist to the other hosts

#### Scenario: Renewal is published without a host request

- **WHEN** a host certificate reaches the renewal threshold
- **THEN** the provider reissues it and publishes the updated encrypted entry

#### Scenario: No merged network state is published

- **WHEN** the provider publishes cache updates
- **THEN** it sends separate encrypted per-host blobs plus metadata and invite records, not one merged network state

### Requirement: Observed activity ingestion

The provider SHALL accept lighthouse observations containing a device key, host ID, served revision, and observation time. It SHALL update last-seen and applied revision from those observations and MUST NOT require or store host health payloads.

#### Scenario: Observation updates last-seen

- **WHEN** the provider receives a host observation from a lighthouse
- **THEN** it records the observation time and served revision

#### Scenario: Observations batch while offline

- **WHEN** hosts fetch state while the provider is disconnected
- **THEN** the lighthouse retains the latest observations and delivers them on reconnect

#### Scenario: No health payload is accepted

- **WHEN** the provider processes lighthouse observations
- **THEN** it does not receive Nebula instance state, handshake details, or agent health reports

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

The administration UI and API SHALL be loopback-only, require authentication, support session revocation, and rate-limit login. The provider MUST NOT expose a device API or offer public self-registration. Lighthouse tunnels SHALL authenticate the provider control-plane certificate, and invitation admission SHALL be rate-limited at the lighthouse.

#### Scenario: Unauthenticated access is rejected

- **WHEN** a request reaches an administrative endpoint without a valid session or API key
- **THEN** the provider rejects it

#### Scenario: Admin UI is not exposed through transfer

- **WHEN** an agent or attacker connects to the public transfer endpoint
- **THEN** no administrative path is reachable there

#### Scenario: Enrollment rate limit

- **WHEN** invitation admission attempts exceed the configured rate
- **THEN** the lighthouse rejects further attempts temporarily

#### Scenario: Provider has no device listener

- **WHEN** the provider is running
- **THEN** it does not listen for host device connections

### Requirement: API versioning

The provider SHALL expose an API version in invites, state, and transfer endpoint responses. It MUST reject an incompatible agent with an actionable error that identifies the supported version.

#### Scenario: Incompatible agent is rejected

- **WHEN** an agent using an unsupported API version enrolls or polls
- **THEN** the provider returns an error naming the supported version
