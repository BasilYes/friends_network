# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
