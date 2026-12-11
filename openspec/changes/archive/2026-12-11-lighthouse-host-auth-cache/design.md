# Design

## Context

See `proposal.md` for motivation. The current provider exposes a loopback device API that the lighthouse reaches through a provider-initiated reverse tunnel; the host's TLS stream is forwarded end to end. The lighthouse already has the provider binding, a persistent state file, and an outbound provider tunnel. The agent already has an Ed25519 device key, a per-membership Nebula X25519 key, and revisioned state handling.

This change removes the provider device path. The lighthouse becomes the only host-facing endpoint, the provider becomes a publish-only peer that connects on demand, and invitation acceptance is the only host-originated payload that reaches the provider.

## Goals / Non-Goals

**Goals:**

- Remove the provider device listener, provider-state TLS forwarding, and signed provider API requests.
- Authenticate hosts at the lighthouse with one-way signed metadata.
- Serve provider-signed, host-encrypted state from a latest-only per-host cache.
- Relay invitation acceptance through the provider's outbound tunnel using a one-time per-invite encryption key.
- Scope each invitation to one designated lighthouse; only ordinary state sync may fail over.
- Push certificate renewals from the provider without a host request.
- Give the provider observed last-seen/revision without receiving host health details.
- Keep the provider reachable only outbound, with a defined connection lifetime.

**Non-Goals:**

- A provider inbound device API, even as a fallback.
- Host health details or renewal requests reaching the provider.
- State history or a merged network state at the lighthouse.
- Lighthouse-side certificate issuance or token redemption.
- Raw invite tokens or device private keys visible to the lighthouse.

## Decisions

### D1. The provider has no device-facing path

The provider keeps only its local administration interface. It does not listen for device API traffic, does not present a device TLS endpoint, and does not receive host state, renewal, or health requests. The lighthouse accepts host connections and serves the cache.

The existing provider-initiated tunnel remains, but it is now a control and update channel: the provider pushes per-host state and invite records, receives relayed invitation acceptance, and reports nothing back except the enrollment result and update acknowledgements.

**Why:** this is the core requirement. It removes the provider's inbound attack surface and makes NAT-only operation the only mode, rather than an option.

**Alternative considered:** keep the provider device API as a fallback for direct/LAN access. Rejected because it preserves two control paths and two authentication models.

### D2. Host authentication is a one-way signed preamble

Every host connection starts with a small framed preamble:

```text
version, provider_id, network_id, device_key, purpose,
invite_hash?, timestamp, nonce, signature
```

`purpose` is `enroll` or `state`. The signature covers the canonical preamble including the lighthouse ID. The lighthouse rejects stale timestamps, replayed nonces, wrong provider/network, or invalid signatures. A successful `enroll` connection is relayed to the provider; a successful `state` connection is served from cache.

There is no server challenge and no host-provider TLS. The host proves possession of its device key, and the provider proves its identity by signing cached state.

**Why:** the device key and replay model already exist. A challenge-response would add state and latency, and the host has no other trusted channel to the provider.

**Alternative considered:** outer mTLS to the lighthouse. Rejected because the lighthouse would still need to decrypt or pass through, and the state envelope already provides provider authentication and confidentiality.

### D3. Cache entry and state envelope

The provider publishes one entry per host:

```text
HostEntry {
  device_key, host_id, revision, state_id, issued_at,
  envelope
}
```

The envelope is the existing per-host `apiv1.State` encrypted to the host's Nebula X25519 key and signed by the provider control-plane Ed25519 key:

```text
provider_id, network_id, host_id, device_key, revision, state_id,
ephemeral_x25519_public_key, nonce, ciphertext, provider_signature
```

`state_id` is the SHA-256 of the ciphertext. The metadata is bound into both the signature and the AEAD associated data. The lighthouse stores the envelope verbatim and only validates the metadata it needs.

**Why:** the lighthouse cannot forge or read state; the host can verify without a live provider connection. Using the Nebula key avoids a second per-host key.

**Alternative considered:** provider-signed plaintext. Rejected because the lighthouse would read state and the cache response would need transport confidentiality.

### D4. One-time per-invite encryption key

At invite creation the provider generates a fresh X25519 keypair for that invite:

- The public key goes into the invite payload.
- The private key is stored encrypted with the provider master key in the invite record.
- The host encrypts the invitation acceptance to that public key.
- The lighthouse relays the opaque ciphertext and never sees the raw token or device payload.
- On successful enrollment the provider decrypts, validates, returns the initial encrypted state, and deletes the private key and invite record state. On expiry or revocation it deletes the key. On a transient rejection it may retain the key until expiry so the host can retry.

The invite acceptance contains the raw token, device metadata, API public key, Nebula public key, existing prefixes, conflicting routes, and exposure hints. The provider response is the initial per-host encrypted state, or a typed rejection.

**Why:** the host must send the raw token to the provider, but the lighthouse must not learn it. A per-invite key limits exposure to one invite and can be discarded without a provider-wide encryption key rotation.

**Alternative considered:** a long-lived provider X25519 key in the trust anchor. Simpler, but one key compromise or one leaked ciphertext affects every invite, and it does not give the one-time property you asked for.

### D5. An invitation is scoped to one lighthouse

Each invite SHALL name exactly one registered lighthouse. The provider selects it at invite creation, records it in the invite, publishes the invite hash only to that lighthouse, and carries only that lighthouse's transfer endpoint in the invite URL. The provider keeps that tunnel connected while the invite is valid. Other lighthouses reject the hash as unknown. After enrollment, the new host's state is still published to all lighthouses so normal sync can fail over.

**Why:** a single relay point removes cross-lighthouse invite fan-out, avoids partial publication, and makes the invitation URL unambiguous. The cost is that enrollment cannot fail over to another lighthouse; the host must retry the same endpoint or obtain a new invite.

**Alternative considered:** publishing an invite to every lighthouse and advertising all endpoints. Rejected for complexity and partial-failure handling.

### D6. Invitation relay uses a provider tunnel stream

For an `enroll` connection, the lighthouse validates the invite hash and opens one stream to the provider over the existing tunnel. The host writes a length-prefixed encrypted acceptance; the lighthouse copies it to the stream; the provider decrypts, processes, and writes a length-prefixed encrypted response; the lighthouse copies it back and closes.

The lighthouse does not parse the acceptance body. It knows only the provider, network, invite hash, device key, and sizes. The provider must be connected because invitation acceptance requires a live provider decision.

Using a stream per invitation, rather than the single serialized control request, keeps concurrent enrollments independent and preserves the existing multiplexer's flow control.

**Why:** this is the smallest replacement for the removed TLS forwarding. It keeps the lighthouse blind to the payload and avoids a new request-ID protocol for concurrent enrollment.

**Alternative considered:** a new control RPC with request IDs. Viable, but more protocol work and no clear benefit over the existing stream multiplexer.

### D7. Provider connection is work-driven

The provider opens outbound tunnels on demand and keeps them while work is pending:

- an invite is created -> connect to that invite's designated lighthouse, publish the hash, and stay connected while any invite targeting that lighthouse is pending;
- an invite is consumed, expires, or is revoked -> keep the tunnel only if other work remains;
- a state change, renewal, or admin action occurs -> connect, publish, then return to idle when no pending work remains;
- a periodic renewal check can connect, publish due renewals, and disconnect.

The provider may also stay connected permanently; the contract only requires it to be connected while an invitation is pending. A disconnected provider does not block cache reads, only new invitations and state publication.

**Why:** the provider is behind NAT and should not carry an always-on listener or needless tunnel load. The invite window is the only period where a host request needs an immediate provider response.

### D8. Provider-push renewal replaces agent renewal requests

The provider tracks each host certificate's `NotAfter` and, at the configured renewal threshold, re-signs the same Nebula public key, addresses, and groups. It publishes the new encrypted entry to the network's lighthouses. The agent applies the newer cached revision using the existing reload/restart rules. An expired certificate can be reissued the same way because the provider already has the host's public key and no invite is needed.

The agent no longer calls a renewal endpoint and no longer decides when to request renewal. It may still warn locally about expiry.

**Why:** the host has no provider channel. The provider already owns the CA and host records, so push renewal is simpler and removes a host-originated request.

**Alternative considered:** relay a renewal request through the lighthouse. Rejected because the user specified that only invitation acceptance reaches the provider.

### D9. Observed activity replaces host health reporting

When the lighthouse serves a host's state, it records the observation locally: device key, host ID, last fetch time, and the revision it served. It reports this to the provider over the tunnel, batching observations while the provider is disconnected. The provider updates last-seen and applied revision from these reports.

The provider does not receive Nebula instance state, handshake details, or agent health payloads. Those remain visible locally through `fn status`; the provider admin shows only the observation-based last-seen and revision.

**Why:** this preserves useful provider visibility without creating a host-to-provider data path.

**Alternative considered:** forward full health reports through the lighthouse. Rejected by the stated “only invite acceptance to the provider” rule.

### D10. Cache updates: deltas while connected, snapshot on connect

```text
Update {
  revision
  mode: delta | snapshot
  hosts_put: [HostEntry]
  hosts_delete: [device_key]
  invites_put: [{ token_hash, expires_at }]
  invites_delete: [token_hash]
  host_seen?: [{ device_key, host_id, revision, seen_at }]
}
```

The provider sends a full per-host snapshot on every tunnel connection and deltas while connected. A snapshot includes the pending invites targeting that lighthouse, not other lighthouses' invites. Network-wide changes (blocklist, CA bundle, lighthouse list, endpoints) publish an entry for every affected host. The lighthouse applies each envelope atomically, rejects malformed or misbound updates, and keeps only the latest entry per host.

### D11. One public transfer port serves state and invitation relay

The host-facing transfer port accepts `enroll` and `state` preambles. It serves `state` even when the provider tunnel is down; it refuses `enroll` when the provider is not connected. There is no provider API forwarding and no raw TLS stream.

The lighthouse can reuse the existing transfer port and frame protocol. A separate cache listener is unnecessary because the state envelope is already signed and encrypted, and the invitation acceptance is opaque ciphertext.

### D12. Per-invite key storage and removal

Add invite encryption key material and the designated lighthouse to the provider's invite record through a new migration: an encrypted X25519 private key, its public key, and the target lighthouse ID. The private key is encrypted with the provider master key, like CA and control-plane material. Clear the private key when the invite is consumed, revoked, or expired.

**Why:** the key is server-side state that must survive a restart while the invite is valid, but must not remain after the invite is no longer usable.

## Risks / Trade-offs

- **Provider offline during enrollment** -> invitation acceptance fails because the provider must decrypt and decide. The provider stays connected while invites are pending, and the host reports an actionable unavailable error.
- **Provider offline during renewal** -> the host keeps its last state and certificate until the provider reconnects and publishes. This matches existing offline behavior; certificate expiry remains the hard limit.
- **Lighthouse compromise** -> it can deny service, withhold older or newer state, and report false last-seen, but it cannot decrypt state, forge state, or redeem an invite. Per-invite ciphertext remains opaque.
- **Invite tampering before use** -> a tampered invite could substitute a different per-invite public key. The existing trusted-channel and fingerprint confirmation remain the mitigation; the provider should also sign the invite payload once a stable trust anchor is available.
- **Missed deltas or lighthouse restart** -> the per-connection snapshot and revision guard restore convergence; a malformed update leaves the previous cache intact.
- **Large snapshots** -> batch per-host entries and respect the tunnel frame limit; do not silently truncate. Add chunking if the expected network size exceeds one frame.
- **Per-invite key loss** -> the provider cannot decrypt acceptance for that invite. Treat it as an unusable invite and require a new one; never fall back to plaintext.
- **Invite target lighthouse unavailable** -> the invite cannot be published or used, and no other lighthouse knows its hash. Fail invite creation or keep the invite unusable until the designated endpoint returns. The host retries the same endpoint or obtains a new invite.
- **Invite scope limits enrollment failover** -> only ordinary state sync can fail over across lighthouses. Enrollment is deliberately pinned to one endpoint for simplicity.
- **Removed provider API** -> existing agents and tests that call the device API fail; this is a deliberate breaking change. The migration plan stages removal.

## Migration Plan

1. Add wire types, host preamble, per-invite key material, envelope crypto, and provider-push renewal helpers with tests.
2. Add provider update publication, invitation target selection and key generation, invite acceptance relay, and observed-activity ingestion while keeping the old device API temporarily.
3. Add the lighthouse cache, host auth, invite relay, offline serving, and observation reporting. Keep raw provider forwarding behind a temporary compatibility switch.
4. Move the agent to cache-only sync and invite acceptance; remove provider state/renew/health requests.
5. Disable and remove the provider device API and raw forwarding once the new path is verified.
6. Update docs, examples, and integration tests; remove compatibility switches in a later change.

Rollback before step 5: re-enable raw forwarding and the provider device API. After step 5, rollback requires redeploying the previous provider and agent versions; the cache remains usable because it is additive.

## Open Questions

- Whether the provider should keep a permanent tunnel or strictly connect per work item. The design allows either; the contract requires connectivity while invites are pending.
- Exact renewal check interval and batching thresholds. These can be tuned without changing the protocol.
- Whether invite observations should be persisted at the lighthouse beyond a restart. The current design can batch in memory and also retain the latest per-host observation in the cache metadata; this is an implementation choice with no spec impact.
