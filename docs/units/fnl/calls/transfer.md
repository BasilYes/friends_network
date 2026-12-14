# `transfer` — host state and enrollment

Owner: fnl
Callers: fn
Processes: processes/enrollment.md, processes/state-publication.md, processes/renewal.md, processes/revocation.md

Each binding owns one public transfer port. Hosts connect there for both
purposes: fetching cached state and redeeming an invite. One page covers both
because they share one listener, one preamble, one nonce cache, and one clock
window; the preamble's `purpose` selects the path.

## Transport

- Plain TCP on the binding's `transfer_port`, whose address is
  `<public_host>:<port>`.
- One connection per request. The host sends one `hostwire` message and reads
  one response.
- A 30-second idle deadline applies to the whole connection.
- `max_transfer_connections` bounds concurrent connections per instance; over
  the limit the listener closes the connection immediately.

## Admission

Every connection starts with a signed `HostAuth` preamble
([`../../../shared/host-auth.md`](../../../shared/host-auth.md)):

1. The preamble must strict-decode as one `hostwire` JSON message.
2. `api_version`, provider, network, and lighthouse instance ID must match the
   binding that owns this port.
3. `purpose` and `invite_hash` must agree: `state` carries no hash, `enroll`
   requires one.
4. The signature must verify with the device key and the timestamp must be
   within five minutes.
5. The `(device_key, nonce)` pair must be new; it is remembered for ten minutes.

A failure is answered in the purpose's envelope (`StateResult` or
`EnrollmentReply`) and the connection is closed before any cache lookup or
provider interaction. A replayed nonce is `conflict`.

## `state`

1. Look up the latest cached entry for the preamble's device key **in this
   binding only**.
2. A missing, deleted, or revoked entry is `not_found`; nothing is served.
3. Otherwise the lighthouse returns `{ok:true, entry}` with the provider-signed,
   host-encrypted envelope verbatim. It cannot read the state.
4. Serving an entry records an observation (device key, host ID, revision,
   time) and reports it to the provider over the tunnel when one is connected.

A host that loses its provider still fetches the last published entry. A host
whose entry was deleted by revocation stops fetching successfully.

Envelope verification and decryption happen on the device; see
[`../../../shared/state-envelope.md`](../../../shared/state-envelope.md).

## `enroll`

1. Enrollment attempts are rate-limited per remote IP with the same limiter and
   window as claims (`claim_rate_limit` / `claim_rate_window_seconds`). Over the
   limit is `rate_limited`.
2. The presented invite hash must be published to this binding and unexpired. An
   unknown or expired hash is `not_found`; the invite is not consumed.
3. A provider tunnel must be connected. Without one the answer is `unavailable`
   ("provider is not connected; retry later") and the invite is not consumed.
4. The lighthouse opens one stream on the tunnel, writes the
   `InviteRelayHeader`, copies the host's opaque acceptance blob, waits for the
   provider's reply blob, and copies it back.
5. Concurrent enrollments use independent streams.

The lighthouse **never parses the acceptance and never stores the token**. It
also enforces the invite hash's scope: an invite designated for another
lighthouse is not published here and cannot be redeemed here. The full message
set is in
[`../../../shared/enrollment-messages.md`](../../../shared/enrollment-messages.md).

## Failure modes

| Condition | Response |
| --- | --- |
| Bad preamble, version, audience, or signature | `unauthorized` |
| Replayed nonce | `conflict` |
| No cached entry / deleted entry | `not_found` |
| Invite hash not published or expired | `not_found` |
| Provider tunnel down | `unavailable` |
| Too many enrollment attempts | `rate_limited` |
| Relay stream or provider answer failed | `unavailable` |

`purpose` values other than `state` and `enroll` are rejected as `bad_request`;
the signature check already refuses them as `unauthorized`.
