# Enrollment messages

Enrollment is a relayed exchange: the host talks to the lighthouse, the
lighthouse opens a stream to the provider, and the provider makes the decision.
Three message types cross that path.

## `InviteRelayHeader`

The lighthouse writes this JSON document as the first `hostwire` message on the
new provider stream:

| Field | Meaning |
| --- | --- |
| `api_version` | `"1"`. |
| `provider_id` | Provider that owns the invite. |
| `network_id` | Network of the invite. |
| `lighthouse_id` | Lighthouse instance ID. |
| `device_key` | Device that presented the `enroll` preamble. |
| `invite_hash` | Hex SHA-256 of the token being redeemed. |

The provider checks that the header names its own provider and the lighthouse
registration the stream belongs to, that the invite record matches the network
and designated lighthouse, that the invite is unused, unrevoked, and unexpired,
and that its one-time private key is still available. Any failure is answered
with an `EnrollmentReply` error; the opaque body is not read.

## Opaque acceptance

After the header the lighthouse copies exactly one `hostwire` blob in each
direction. The first is the host's `SealedBox` containing an
`InviteAcceptance`; the second is the provider's `EnrollmentReply`.

The lighthouse **never parses the acceptance and never stores the token**. It has
already checked that the invite hash is published to this binding and unexpired,
and it refuses enrollment while the provider tunnel is down without consuming the
invite. Otherwise its role is byte-for-byte copy.

## `EnrollmentReply`

The provider's answer to the lighthouse, and therefore to the host:

| Field | Meaning |
| --- | --- |
| `sealed` | A `SealedBox` encrypted to the host's Nebula public key. Mutually exclusive with `error`. |
| `error` | A typed error when the relay was refused before it could answer with state. |

The host opens `sealed` with its membership Nebula private key and the
`FNENROLLRESULT1` associated data, then strict-decodes the result.

## `EnrollmentResult`

The plaintext inside `sealed`:

| Field | Meaning |
| --- | --- |
| `ok` | Whether enrollment succeeded. |
| `entry` | The initial `HostEntry`, when `ok`. |
| `error` | A typed rejection, when not `ok`. |

Before building the result the provider verifies that the acceptance decrypts
under the invite audience and that its provider, network, device key, and token
hash match the header and the invite. It then runs the normal enrollment path:
allocate addresses (IPv6-only on an IPv4 conflict), sign the certificate, record
the device and host, consume the invite, bump the revision, publish the network
update, and return the host's entry.

## Ordering and failure

1. The invite is consumed only after successful enrollment. A rejected
   enrollment leaves it usable until expiry or revocation.
2. The new host entry plus the invite deletion are published to the designated
   lighthouse over the provider tunnel, so a host that lost the reply can fetch
   the initial entry from the cache.
3. The host's client treats a lost reply as recoverable: if the reply does not
   arrive, it performs one state fetch against the same endpoint and accepts the
   cached entry when present.
4. Errors after the header — an invalid acceptance, a used invite, a
   provisioning failure — travel as `EnrollmentResult.error` inside the sealed
   reply whenever the host's Nebula key is available, and as a plain
   `EnrollmentReply.error` otherwise.

See [invite-token.md](invite-token.md), [sealed-box.md](sealed-box.md), and
[host-auth.md](host-auth.md) for the surrounding pieces.
