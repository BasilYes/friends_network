# lighthouse-state-cache Specification

## Purpose

Defines the host-facing lighthouse control path: one-way host authentication, a latest-only cache of provider-signed and host-encrypted per-host state, invitation admission and relay, observed host activity, and cache serving while the provider is offline.

## Requirements

### Requirement: Host-facing lighthouse control path

The lighthouse SHALL be the only host-facing control endpoint. Hosts MUST NOT connect to the provider, and the provider MUST NOT expose a device API listener. Host state and invitation relay traffic SHALL use a lighthouse transfer endpoint.

#### Scenario: Host fetches state from the lighthouse

- **WHEN** an enrolled host needs its latest state
- **THEN** it connects to a lighthouse transfer endpoint and never to the provider

#### Scenario: Provider has no device listener

- **WHEN** the provider is running
- **THEN** it exposes only its local administration interface and no device-facing API

#### Scenario: Invitation acceptance goes through the designated lighthouse

- **WHEN** a host accepts an invitation
- **THEN** the acceptance is relayed through the single lighthouse named in the invite over the provider's outbound tunnel

### Requirement: One-way host authentication

The lighthouse SHALL require a signed preamble on every host connection before serving state or relaying enrollment. The preamble MUST bind the provider identifier, network identifier, device key, purpose, timestamp, and a fresh nonce, and the purpose MUST be `enroll` or `state`.

#### Scenario: Authorized state request is served

- **WHEN** a host presents a valid unexpired signature for its device key, provider, network, and `state` purpose
- **THEN** the lighthouse serves the host's cached entry

#### Scenario: Valid enrollment preamble is admitted

- **WHEN** a joining device presents a valid signature for an `enroll` purpose and a published unexpired invite hash
- **THEN** the lighthouse relays the enrollment to the provider

#### Scenario: Missing preamble is rejected

- **WHEN** a client connects to the transfer port without the host-authentication preamble
- **THEN** the lighthouse closes the connection without serving state or relaying enrollment

#### Scenario: Stale or replayed signature is rejected

- **WHEN** a preamble timestamp is outside the allowed clock skew or its nonce has already been used
- **THEN** the lighthouse rejects the connection

#### Scenario: Wrong audience is rejected

- **WHEN** a preamble names a different provider, network, or lighthouse than the one receiving it
- **THEN** the lighthouse rejects the connection

### Requirement: Host admission from published metadata

The lighthouse SHALL serve a state request only when the provider has published a current host entry for the presented device key and the entry has not been deleted or revoked. An `enroll` request SHALL be admitted only by the invite rules.

#### Scenario: Published host is served

- **WHEN** an enrolled device presents a valid signature and its device key has a current host entry
- **THEN** the lighthouse returns the cached entry

#### Scenario: Unknown device is rejected

- **WHEN** a device presents a valid signature but no host entry exists for its device key
- **THEN** the lighthouse refuses to serve state

#### Scenario: Revoked host is rejected

- **WHEN** the provider publishes deletion or revocation of a host entry
- **THEN** subsequent connections for that device key are refused

### Requirement: Signed and host-encrypted state

Each cached state blob SHALL be signed by the provider control-plane key and encrypted to the host's Nebula public key. The lighthouse MUST store the blob as opaque bytes and MUST NOT require its contents, and the host MUST verify the provider signature and binding before applying the state.

#### Scenario: Lighthouse stores opaque ciphertext

- **WHEN** the provider publishes a host state blob
- **THEN** the lighthouse stores and serves it without decrypting it

#### Scenario: Host verifies and decrypts its state

- **WHEN** a host retrieves its cached blob
- **THEN** it verifies the provider signature and provider, network, host, device, revision, and state-ID binding before decrypting and validating the state

#### Scenario: Tampered or misbound blob is rejected

- **WHEN** a blob's signature, ciphertext, host binding, or state ID does not match
- **THEN** the host rejects the state and does not apply it

### Requirement: Latest-only per-host cache

The lighthouse SHALL store, for each binding, at most one current blob per
device key, together with its metadata and that binding's invite table. It MUST
NOT retain state history or share entries across bindings.

#### Scenario: Newer revision replaces an entry

- **WHEN** a binding's provider publishes a host entry with a higher revision
- **THEN** the lighthouse replaces the previous entry for that device key in
  that binding

#### Scenario: Older revision is ignored

- **WHEN** a binding's provider publishes a host entry with a revision lower
  than the cached entry
- **THEN** the lighthouse keeps the cached entry

#### Scenario: Conflicting equal revision is rejected

- **WHEN** a binding's provider publishes the same revision with a different
  state ID for an existing entry
- **THEN** the lighthouse rejects the update and reports the conflict

#### Scenario: Cache has no history

- **WHEN** a host entry is replaced or deleted
- **THEN** the lighthouse does not retain any earlier blob for that host

#### Scenario: Bindings do not share entries

- **WHEN** two bindings cache an entry for the same device key
- **THEN** each binding stores and serves only its own entry

### Requirement: Revisioned cache updates

The provider SHALL publish host and invite changes over the authenticated
binding tunnel as revisioned updates, with a full per-host resync after every
tunnel connection. The lighthouse MUST apply a valid update atomically to that
binding and MUST reject malformed, mismatched, or incomplete updates.

#### Scenario: Delta update is applied

- **WHEN** a binding's provider publishes changed host entries and deletions
  during a live tunnel
- **THEN** the lighthouse applies exactly those changes to that binding's
  latest-only cache

#### Scenario: Reconnect triggers a per-host resync

- **WHEN** a binding's provider establishes or re-establishes a tunnel
- **THEN** it publishes that binding's current per-host entries and pending
  invites so the cache converges

#### Scenario: Network-wide change updates every affected host

- **WHEN** a blocklist, CA bundle, lighthouse list, or endpoint change alters
  every host's state in a binding
- **THEN** the provider publishes an updated entry for every affected host

#### Scenario: Invalid update is rejected atomically

- **WHEN** an update is malformed, for a different provider or network, or
  fails validation
- **THEN** the lighthouse applies none of it and retains the previous cache

#### Scenario: Update cannot cross bindings

- **WHEN** an update arrives on one binding's tunnel
- **THEN** its entries and deletions are applied only to that binding

### Requirement: Cache reads with provider offline

When a binding's provider tunnel is not connected, the lighthouse SHALL serve an
authorized host that binding's cached entry. It MUST refuse invitation
enrollment for that binding while its provider is not connected. Other bindings
MUST remain unaffected.

#### Scenario: Cache is served while the provider is offline

- **WHEN** an authorized host requests state while that binding's provider
  tunnel is not connected
- **THEN** the lighthouse returns the cached entry and revision for that binding

#### Scenario: Enrollment is refused while the provider is offline

- **WHEN** a host presents a valid enrollment preamble and that binding's
  provider is not connected
- **THEN** the lighthouse returns an unavailable result and does not consume the
  invite

#### Scenario: Other bindings are unaffected

- **WHEN** one binding's provider is offline
- **THEN** hosts on other bindings still read cached state and enroll

#### Scenario: Cache miss is reported

- **WHEN** an authorized device has no cached entry
- **THEN** the lighthouse reports that no state is available for that device

### Requirement: Invite admission

The provider SHALL publish each invite's token hash and expiry only to the
invitation's designated lighthouse binding. A lighthouse SHALL admit an
enrollment connection only when the presented hash is published in that binding
and unexpired, and MUST NOT require or store the raw invite token.

#### Scenario: Unexpired invite is admitted

- **WHEN** a joining device presents an invite hash that is published and
  unexpired
- **THEN** the lighthouse starts the invitation relay

#### Scenario: Unknown invite hash is rejected

- **WHEN** a joining device presents a hash that has not been published to this
  lighthouse binding
- **THEN** the lighthouse rejects the connection

#### Scenario: Non-designated lighthouse rejects the invite

- **WHEN** a joining device presents an invite hash at a binding other than the
  designated one
- **THEN** the lighthouse rejects the connection because it never received that
  hash

#### Scenario: Expired invite is rejected

- **WHEN** a joining device presents a published hash whose expiry has passed
- **THEN** the lighthouse rejects the connection even if the entry has not yet
  been removed

#### Scenario: Raw token is never stored

- **WHEN** an invite is created or published
- **THEN** the lighthouse receives only the token hash and expiry, not the raw
  token

### Requirement: Invite acceptance relay

The designated lighthouse SHALL relay an enrollment connection's opaque encrypted acceptance to the connected provider over a tunnel stream and return the provider's encrypted response to the host. It MUST NOT parse or store the acceptance payload.

#### Scenario: Acceptance is relayed to the provider

- **WHEN** an admitted enrollment sends its encrypted acceptance to the designated lighthouse
- **THEN** the lighthouse opens a provider stream and copies the acceptance without reading it

#### Scenario: Provider response is returned to the host

- **WHEN** the provider returns an encrypted initial state or rejection
- **THEN** the lighthouse forwards the response to the enrolling host

#### Scenario: Payload is opaque to the lighthouse

- **WHEN** the lighthouse relays an acceptance or response
- **THEN** it handles the payload as ciphertext and does not extract the token, device keys, or state

#### Scenario: Concurrent enrollments are independent

- **WHEN** two hosts accept invitations through the same lighthouse
- **THEN** each enrollment uses its own provider stream and does not serialize behind the other

### Requirement: Invite confirmation and cleanup

The designated lighthouse MUST NOT consume an invite merely by admitting a connection. It SHALL remove the invite when the provider confirms successful enrollment with the new host's initial state and an invite deletion aimed at that lighthouse, or when the provider explicitly deletes it. An invite rejected without a host state SHALL remain until expiry or explicit deletion.

#### Scenario: Successful enrollment removes the invite

- **WHEN** the provider publishes the new host's initial state and deletes the used invite from the designated lighthouse
- **THEN** the lighthouse stores the host entry and removes the invite

#### Scenario: Rejection leaves the invite until expiry

- **WHEN** enrollment is rejected and the provider publishes no host entry or invite deletion
- **THEN** the lighthouse keeps the invite until its expiry

#### Scenario: Explicit deletion removes an unused invite

- **WHEN** the provider publishes deletion of an invite
- **THEN** the lighthouse removes it and rejects further attempts with that hash

#### Scenario: Expired invite is cleaned up

- **WHEN** an invite passes its expiry without being used
- **THEN** the lighthouse may remove it opportunistically and MUST reject any later attempt

### Requirement: Observed host activity

The lighthouse SHALL record, per binding, the last successful state fetch time
and served revision for each host and report those observations to that
binding's provider. It MUST NOT report Nebula instance state, handshake details,
or other host health payloads.

#### Scenario: Successful fetch is observed

- **WHEN** the lighthouse serves a host's cached state
- **THEN** it records the device key, host ID, served revision, observation
  time, and owning binding

#### Scenario: Observations are reported to the provider

- **WHEN** a binding's provider is connected or reconnects
- **THEN** the lighthouse delivers that binding's observed activity so the
  provider can update last-seen and applied revision

#### Scenario: Health details are not reported

- **WHEN** the lighthouse reports observed activity
- **THEN** it does not include Nebula instance state, handshake details, or
  agent health payloads

#### Scenario: Observations survive provider downtime

- **WHEN** hosts fetch state while a binding's provider is offline
- **THEN** the lighthouse retains the latest observation per host and reports it
  when that provider reconnects

#### Scenario: Observations do not cross bindings

- **WHEN** a binding's provider reconnects
- **THEN** it receives only observations for its own binding

### Requirement: Per-binding cache isolation

A lighthouse serving multiple bindings SHALL keep each binding's host entries,
invite hashes, revision counter, and observations separate. A read, update, or
observation for one binding MUST NOT expose or modify another binding's data.

#### Scenario: Same device key in two bindings

- **WHEN** the same device key has cached entries in two bindings
- **THEN** a state request on one binding's transfer port returns only that
  binding's entry

#### Scenario: Invite hash isolation

- **WHEN** an invite hash is published to one binding
- **THEN** an enrollment presenting that hash on another binding's transfer port
  is rejected

#### Scenario: Revision counters are independent

- **WHEN** one binding applies a higher revision
- **THEN** the other bindings' revision counters are unchanged
