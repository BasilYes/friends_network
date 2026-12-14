# Host authentication

Every host connection to a lighthouse transfer endpoint opens with one signed
`HostAuth` document. Nothing is served and no relay stream is opened until the
preamble verifies against the binding that owns the transfer port.

## Fields

| Field | Meaning |
| --- | --- |
| `api_version` | `"1"`. Any other value is refused. |
| `provider_id` | Provider that owns the binding. |
| `network_id` | Network that owns the binding. |
| `lighthouse_id` | The lighthouse's stable **instance ID**, not a provider-local registration ID. |
| `device_key` | Base64 (standard) raw Ed25519 public key of the device. |
| `purpose` | `state` or `enroll`. |
| `invite_hash` | Hex SHA-256 of the invite token. Required for `enroll`, absent for `state`. |
| `timestamp` | Unix seconds when the preamble was signed. |
| `nonce` | Base64url random value, 16 bytes from the agent. |
| `signature` | Base64 (standard) Ed25519 signature over the canonical bytes below. |

## Canonical signing bytes

The signature covers these values joined by `\n`, with the timestamp in decimal
seconds:

```text
FNHOST1
<provider_id>
<network_id>
<lighthouse_id>
<purpose>
<device_key>
<invite_hash>
<timestamp>
<nonce>
```

`FNHOST1` is the scheme identifier. Binding the lighthouse ID into the signed
bytes means a preamble signed for one lighthouse cannot be replayed at another.

## Rules

- `api_version` must be `1`.
- `provider_id` and `network_id` must equal the binding that accepted the
  connection; a transfer port belongs to exactly one binding.
- `lighthouse_id` must equal the instance ID of the accepting lighthouse.
- `purpose` must be one of the two values above.
- `invite_hash` must be present for `enroll` and absent for `state`.
- The timestamp must be within five minutes (`signing.MaxClockSkew`) of the
  verifier's clock in either direction.
- The nonce must be non-empty and must not have been seen before for the same
  device key within twice the clock-skew window (ten minutes). A repeat is
  refused as a conflict even when the signature is otherwise valid.
- The signature must verify against `device_key` over the canonical bytes.

An `enroll` preamble is only the first gate: the invite hash must also have been
published to that binding and must not be expired. See
[invite-token.md](invite-token.md).

## Refusals

Validation happens before any cache lookup or provider stream. The refusal
travels as the purpose's normal response envelope:

- `state`: `StateResult` with `ok: false` and an error code.
- `enroll`: `EnrollmentReply` with `error`.

Unknown version, wrong provider/network/lighthouse, bad signature, missing
nonce, and an `invite_hash` that contradicts `purpose` are `unauthorized`. A
replayed nonce is `conflict`. The connection is closed after the refusal, and
the lighthouse keeps no record of the attempt beyond rate-limit state.
