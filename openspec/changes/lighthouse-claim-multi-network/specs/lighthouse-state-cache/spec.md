# Spec Delta

## MODIFIED Requirements

### Requirement: Latest-only per-host cache

The lighthouse SHALL store, for each binding, at most one current blob per device key, together with its metadata and that binding's invite table. It MUST NOT retain state history or share entries across bindings.

#### Scenario: Newer revision replaces an entry

- **WHEN** a binding's provider publishes a host entry with a higher revision
- **THEN** the lighthouse replaces the previous entry for that device key in that binding

#### Scenario: Older revision is ignored

- **WHEN** a binding's provider publishes a host entry with a revision lower than the cached entry
- **THEN** the lighthouse keeps the cached entry

#### Scenario: Conflicting equal revision is rejected

- **WHEN** a binding's provider publishes the same revision with a different state ID for an existing entry
- **THEN** the lighthouse rejects the update and reports the conflict

#### Scenario: Cache has no history

- **WHEN** a host entry is replaced or deleted
- **THEN** the lighthouse does not retain any earlier blob for that host

#### Scenario: Bindings do not share entries

- **WHEN** two bindings cache an entry for the same device key
- **THEN** each binding stores and serves only its own entry

### Requirement: Revisioned cache updates

The provider SHALL publish host and invite changes over the authenticated binding tunnel as revisioned updates, with a full per-host resync after every tunnel connection. The lighthouse MUST apply a valid update atomically to that binding and MUST reject malformed, mismatched, or incomplete updates.

#### Scenario: Delta update is applied

- **WHEN** a binding's provider publishes changed host entries and deletions during a live tunnel
- **THEN** the lighthouse applies exactly those changes to that binding's latest-only cache

#### Scenario: Reconnect triggers a per-host resync

- **WHEN** a binding's provider establishes or re-establishes a tunnel
- **THEN** it publishes that binding's current per-host entries and pending invites so the cache converges

#### Scenario: Network-wide change updates every affected host

- **WHEN** a blocklist, CA bundle, lighthouse list, or endpoint change alters every host's state in a binding
- **THEN** the provider publishes an updated entry for every affected host

#### Scenario: Invalid update is rejected atomically

- **WHEN** an update is malformed, for a different provider or network, or fails validation
- **THEN** the lighthouse applies none of it and retains the previous cache

#### Scenario: Update cannot cross bindings

- **WHEN** an update arrives on one binding's tunnel
- **THEN** its entries and deletions are applied only to that binding

### Requirement: Cache reads with provider offline

When a binding's provider tunnel is not connected, the lighthouse SHALL serve an authorized host that binding's cached entry. It MUST refuse invitation enrollment for that binding while its provider is not connected. Other bindings MUST remain unaffected.

#### Scenario: Cache is served while the provider is offline

- **WHEN** an authorized host requests state while that binding's provider tunnel is not connected
- **THEN** the lighthouse returns the cached entry and revision for that binding

#### Scenario: Enrollment is refused while the provider is offline

- **WHEN** a host presents a valid enrollment preamble and that binding's provider is not connected
- **THEN** the lighthouse returns an unavailable result and does not consume the invite

#### Scenario: Other bindings are unaffected

- **WHEN** one binding's provider is offline
- **THEN** hosts on other bindings still read cached state and enroll

#### Scenario: Cache miss is reported

- **WHEN** an authorized device has no cached entry
- **THEN** the lighthouse reports that no state is available for that device

### Requirement: Invite admission

The provider SHALL publish each invite's token hash and expiry only to the invitation's designated lighthouse binding. A lighthouse SHALL admit an enrollment connection only when the presented hash is published in that binding and unexpired, and MUST NOT require or store the raw invite token.

#### Scenario: Unexpired invite is admitted

- **WHEN** a joining device presents an invite hash that is published and unexpired
- **THEN** the lighthouse starts the invitation relay

#### Scenario: Unknown invite hash is rejected

- **WHEN** a joining device presents a hash that has not been published to this lighthouse binding
- **THEN** the lighthouse rejects the connection

#### Scenario: Non-designated lighthouse rejects the invite

- **WHEN** a joining device presents an invite hash at a binding other than the designated one
- **THEN** the lighthouse rejects the connection because it never received that hash

#### Scenario: Expired invite is rejected

- **WHEN** a joining device presents a published hash whose expiry has passed
- **THEN** the lighthouse rejects the connection even if the entry has not yet been removed

#### Scenario: Raw token is never stored

- **WHEN** an invite is created or published
- **THEN** the lighthouse receives only the token hash and expiry, not the raw token

### Requirement: Observed host activity

The lighthouse SHALL record, per binding, the last successful state fetch time and served revision for each host and report those observations to that binding's provider. It MUST NOT report Nebula instance state, handshake details, or other host health payloads.

#### Scenario: Successful fetch is observed

- **WHEN** the lighthouse serves a host's cached state
- **THEN** it records the device key, host ID, served revision, observation time, and owning binding

#### Scenario: Observations are reported to the provider

- **WHEN** a binding's provider is connected or reconnects
- **THEN** the lighthouse delivers that binding's observed activity so the provider can update last-seen and applied revision

#### Scenario: Health details are not reported

- **WHEN** the lighthouse reports observed activity
- **THEN** it does not include Nebula instance state, handshake details, or agent health payloads

#### Scenario: Observations survive provider downtime

- **WHEN** hosts fetch state while a binding's provider is offline
- **THEN** the lighthouse retains the latest observation per host and reports it when that provider reconnects

#### Scenario: Observations do not cross bindings

- **WHEN** a binding's provider reconnects
- **THEN** it receives only observations for its own binding

## ADDED Requirements

### Requirement: Per-binding cache isolation

A lighthouse serving multiple bindings SHALL keep each binding's host entries, invite hashes, revision counter, and observations separate. A read, update, or observation for one binding MUST NOT expose or modify another binding's data.

#### Scenario: Same device key in two bindings

- **WHEN** the same device key has cached entries in two bindings
- **THEN** a state request on one binding's transfer port returns only that binding's entry

#### Scenario: Invite hash isolation

- **WHEN** an invite hash is published to one binding
- **THEN** an enrollment presenting that hash on another binding's transfer port is rejected

#### Scenario: Revision counters are independent

- **WHEN** one binding applies a higher revision
- **THEN** the other bindings' revision counters are unchanged
