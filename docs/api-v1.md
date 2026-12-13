# API v1 contract

All components speak API version `1`. The provider exposes only a loopback
administration interface; hosts use the lighthouse transfer endpoint. There is
no provider device API, no host TLS-to-provider path, and no signed HTTP device
request.

The machine-readable examples live in [`examples/`](examples/) and are parsed by
`docs/docs_test.go`.

## Framing

Host, lighthouse, and provider relay messages are length-prefixed: a four-byte
big-endian length followed by that many bytes. JSON messages are strict-decoded
with unknown fields rejected. One message is limited to 8 MiB.

## Host-authentication preamble

Every host connection starts with one framed `HostAuth` JSON document:

```json
{
  "api_version": "1",
  "provider_id": "pr_...",
  "network_id": "nw_...",
  "lighthouse_id": "lh_...",
  "device_key": "base64 raw Ed25519 public key",
  "purpose": "state",
  "invite_hash": "",
  "timestamp": 1796935200,
  "nonce": "base64url random nonce",
  "signature": "base64 Ed25519 signature"
}
```

`purpose` is `state` or `enroll`. `invite_hash` is required for `enroll` and
must be empty for `state`. The signature covers these bytes joined by `\n`:

```text
FNHOST1
<provider_id>
<network_id>
<lighthouse_id>
<purpose>
<device_key>
<invite_hash>
<unix timestamp>
<nonce>
```

`lighthouse_id` is the lighthouse's stable **instance ID**, not a provider-local
registration ID. The lighthouse rejects a missing preamble, an unknown purpose,
a provider or network that does not match the binding that owns the transfer
port, a different lighthouse ID, a timestamp outside five minutes, a replayed
nonce, or an invalid signature.

## State request and response

After a valid `state` preamble the lighthouse answers with one `StateResult`:

```json
{"ok": true, "entry": { /* HostEntry */ }}
```

or

```json
{"ok": false, "error": {"code": "not_found", "message": "no cached state for this device"}}
```

The entry is served only when the provider has published a current entry for the
device key. A revoked or deleted entry is refused. The lighthouse stores and
serves the envelope as opaque bytes.

## State envelope

```json
{
  "device_key": "base64 raw Ed25519 device key",
  "host_id": "host_...",
  "revision": 42,
  "state_id": "hex sha256 of ciphertext",
  "issued_at": "2026-12-10T20:00:00Z",
  "envelope": {
    "provider_id": "pr_...",
    "network_id": "nw_...",
    "host_id": "host_...",
    "device_key": "base64 raw Ed25519 device key",
    "revision": 42,
    "state_id": "hex sha256 of ciphertext",
    "ephemeral_public_key": "base64 raw X25519 key",
    "nonce": "base64 AES-GCM nonce",
    "ciphertext": "base64 AES-256-GCM ciphertext",
    "signature": "base64 provider Ed25519 signature"
  }
}
```

The provider encrypts the serialized `State` to the host's Nebula X25519 public
key using an ephemeral X25519 key, HKDF-SHA256, and AES-256-GCM. Associated data
binds provider, network, host, device key, and revision. The provider signs a
canonical form of the envelope with its control-plane Ed25519 key; the signature
also binds the ephemeral key, nonce, ciphertext, and `state_id`.

The host verifies the pinned provider signing key, every binding, the revision,
and `state_id`, then decrypts and strict-decodes the state. A tampered, misbound,
wrong-key, or wrong-state-ID blob is rejected.

## Invite

See [`examples/invite.json`](examples/invite.json). Invite links carry a
base64url JSON payload in the URL fragment:

```text
friendsnet://join#<base64url(invite json)>
```

An invite names exactly one designated lighthouse and carries only that
transfer endpoint. It contains the provider ID and display name, network ID and
name, control-plane SPKI fingerprint and Ed25519 signing public key, CA
fingerprint, a fresh one-time X25519 encryption public key, a single-use token,
and optional proposed name, groups, and exposure hints.

## Enrollment relay

An `enroll` preamble carries the invite hash (`sha256` of the token). The
lighthouse admits it only if that hash was published to this lighthouse and is
unexpired, and only while the provider tunnel is connected. It does not consume
the invite by admitting it.

The host then sends one framed `SealedBox` containing an `InviteAcceptance`
encrypted to the invite's one-time X25519 public key with HKDF-SHA256,
AES-256-GCM, and associated data binding provider, network, and invite hash.
The acceptance contains the raw token, device metadata, API and Nebula public
keys, existing prefixes, conflicting routes, and exposure hints.

The lighthouse opens a provider stream, sends an `InviteRelayHeader` (provider,
network, lighthouse, device key, invite hash), copies the opaque acceptance
frame, and copies the provider's framed reply back. It never parses the
acceptance and never stores the token.

The provider reply is an `EnrollmentReply`: either a typed `Error`, or a
`SealedBox` encrypted to the host's Nebula public key. Opening it yields an
`EnrollmentResult` with the initial `HostEntry` or a typed rejection. The
provider deletes the invite only after successful enrollment and publishes the
new host entry plus the invite deletion to the designated lighthouse.

## Lighthouse claim

A provider posts a `ClaimRequest` to the lighthouse claim listener over mutual
TLS:

```json
{
  "api_version": "1",
  "code": "single-use claim code",
  "provider_id": "pr_...",
  "provider_name": "Alice",
  "control_plane_fingerprint": "sha256:...",
  "network_id": "nw_...",
  "network_name": "family"
}
```

A valid, unexpired, unused code is accepted immediately unless the lighthouse
enables `claim_require_approval`. A network ID may be bound only once per
lighthouse instance; a duplicate claim is refused without disturbing the
existing binding. The lighthouse allocates one transfer port and one UDP port
for the binding and answers with a `ClaimResponse`; see
[`examples/claim-response.json`](examples/claim-response.json):

```json
{
  "status": "approved",
  "claim_id": "claim_...",
  "lighthouse_id": "lh_...",
  "lighthouse_name": "lh1",
  "lighthouse_identity_key": "base64 raw Ed25519 public key",
  "lighthouse_nebula_key": "PEM Nebula public key",
  "transfer_endpoint": {
    "lighthouse_id": "lh_...",
    "address": "lh1.example.net:20000",
    "nebula_underlay": "lh1.example.net:6001"
  },
  "underlay": "lh1.example.net:6001",
  "udp_port": 6001
}
```

`lighthouse_id` and `transfer_endpoint.lighthouse_id` are the lighthouse
instance ID. `underlay`, `transfer_endpoint.nebula_underlay`, and `udp_port`
identify the UDP endpoint assigned to this binding. The provider records them
per registration and advertises them to agents. A second claim creates its own
transfer endpoint, underlay, and UDP port.

In approval mode, the provider waits for the operator's decision. Rejection
closes the connection without binding; an approval-time failure (for example a
duplicate network or port exhaustion) is returned as a typed error.

## Provider registration identity

The provider stores a local registration ID and the lighthouse instance ID for
each claimed network. The local ID is used by provider administration, invite
foreign keys, and tunnel management. The instance ID is used in transfer
endpoints, `State.Lighthouses[].ID`, `LighthouseConfig.Lighthouses[].ID`, and
host-authentication audiences. Existing rows migrate with
`instance_id = id`.

## State document

See [`examples/state.json`](examples/state.json). The state is typed and
network-scoped:

- provider and network identity, control-plane fingerprint and signing key
- allowed CIDRs, group catalog, known host names
- membership certificate, CA trust bundle, blocklist, addresses, groups
- lighthouse overlay addresses and public underlay addresses; lighthouse IDs are
  instance IDs
- transfer endpoint list for state-sync failover
- monotonically increasing revision

It contains no local paths, TUN device, listen port, DNS, unsafe routes, hooks,
or firewall rules. Those are device-owned.

## Provider tunnel control messages

The provider opens one HTTP/2 `CONNECT /tunnel` stream per binding. It names the
network in the `X-Friendsnet-Network` request header; HTTP/2 CONNECT cannot carry
a query string. The lighthouse matches the peer certificate fingerprint and
network ID to one binding. A missing header is accepted only when exactly one
binding matches the certificate, preserving older-provider behavior. An unknown
network or a certificate that matches no binding is rejected.

The tunnel carries typed control messages. The provider sends `provision` and
`revoke` for its binding, plus revisioned cache updates:

```json
{
  "type": "cache_update",
  "cache_update": {
    "revision": 42,
    "mode": "delta",
    "hosts_put": [ /* HostEntry */ ],
    "hosts_delete": ["base64 device key"],
    "invites_put": [{"token_hash": "hex", "expires_at": "..."}],
    "invites_delete": ["hex"]
  }
}
```

`mode` is `delta` or `snapshot`; a snapshot replaces the host and invite tables.
Updates are applied atomically to the tunnel's binding after provider/network
checks and revision ordering. An equal-revision state-ID conflict rejects the
whole update. Entries, invites, observations, and revision counters never cross
bindings, and the lighthouse stores no history.

`provision` includes the binding's `listen_port`; the lighthouse rejects a
configuration whose listen port does not equal the UDP port allocated at claim
time. The provisioned certificate and configuration are stored under
`nebula/<binding>/`, and each binding has its own Nebula process.

The lighthouse reports observed activity with `type: "host_observed"` and a
list of `{device_key, host_id, revision, seen_at}`. The provider applies an
observation only to a host that belongs to the tunnel's network. It never
reports Nebula instance state, handshake details, or agent health payloads.

## Errors

```json
{"code": "incompatible_version", "message": "unsupported API version \"0\"; this provider supports 1", "supported_version": "1"}
```

Codes: `bad_request`, `unauthorized`, `forbidden`, `not_found`, `conflict`,
`expired`, `used`, `incompatible_version`, `rate_limited`, `unavailable`,
`internal`.

## Local agent configuration

See [`examples/agent-config.json`](examples/agent-config.json). The file lives
at `$FN_DIR/config.json` and contains provider trust anchors (including the
control-plane signing key), memberships, and local guardrails. Device and Nebula
private keys live beside it with mode `0600`; they are never part of a request.

## Exposure policy

The local `expose.yaml` is the only exposure source of truth. See
[`examples/expose.yaml`](examples/expose.yaml).
