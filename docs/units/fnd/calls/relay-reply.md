# `relay-reply` — enrollment reply

Owner: fnd
Callers: fnl
Processes: processes/enrollment.md

Enrollment crosses the provider tunnel as a stream opened by the lighthouse. The
lighthouse copies bytes it cannot read; the provider is the only party that
decrypts the acceptance and decides the enrollment. This page covers the
provider end of that stream.

## Stream shape

The lighthouse opens one stream on the binding's tunnel and writes:

1. One `hostwire` JSON `InviteRelayHeader` naming provider, network, lighthouse
   instance ID, device key, and invite hash.
2. One `hostwire` blob: the host's `SealedBox` containing the encrypted
   `InviteAcceptance`.

The provider reads both through the relay stream's local pipe, then writes one
`hostwire` blob back: an `EnrollmentReply` whose `sealed` field holds an
encrypted `EnrollmentResult`, or whose `error` field explains a refusal. The
lighthouse copies that blob to the host.

The message definitions are in
[`../../../shared/enrollment-messages.md`](../../../shared/enrollment-messages.md).

## Provider admission

Before reading the acceptance, the provider checks:

| Check | Failure |
| --- | --- |
| Header API version is `1`. | `incompatible_version` |
| Header provider matches this provider and lighthouse matches this registration. | `forbidden` |
| An invite exists with that token hash. | `not_found` |
| Invite network and designated lighthouse match the header and registration. | `forbidden` |
| Invite is unused. | `used` |
| Invite is not revoked. | `forbidden` |
| Invite is unexpired. | `expired` |
| The invite's encrypted X25519 private key is still present and unlocks with the master key. | `unavailable` |

It then opens the acceptance with the invite audience and verifies:

- the acceptance's provider and network match the invite,
- its device key equals the preamble/header device key,
- its token hash equals the header's invite hash,
- the decoded acceptance strict-decodes as `InviteAcceptance`.

A failure is sealed to the host's Nebula key when that key is available, so the
device sees the actionable error and the lighthouse sees only opaque bytes.

## Enrollment outcome

On success the provider runs the normal enrollment path: unique host name,
group validation, address allocation (IPv6-only when the device reports an IPv4
conflict), certificate signing by the active CA, device and host upsert,
one-time invite consumption, revision bump, and a network publication. It then
builds the host's initial state entry and returns `EnrollmentResult{ok:true,
entry}`.

Failure outcomes are `EnrollmentResult{ok:false, error}` with the same codes the
direct enrollment path uses: `bad_request`, `not_found`, `used`, `expired`,
`forbidden`, `conflict`, `internal`.

## Publication and invite lifecycle

- The invite is marked used and its private key cleared only after successful
  enrollment. A rejection leaves it usable until expiry or explicit revocation.
- Success publishes the new host entry to the designated lighthouse plus the
  invite hash deletion, in one network publication.
- The host that lost the reply can fetch the initial entry from the lighthouse
  cache; the stream result is not required for recovery.
- If the invite was consumed but the reply write fails, the host's fallback fetch
  still obtains the entry and the provider has not left a usable invite behind.

## Errors on the wire

The provider never writes raw tunnel framing. It writes exactly one
`hostwire`-framed `EnrollmentReply` blob and closes its end. A malformed header,
an unreadable stream, or a write failure ends the stream without a second reply;
the lighthouse converts a missing reply into `unavailable` for the host.
