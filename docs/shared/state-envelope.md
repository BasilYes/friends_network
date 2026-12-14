# State envelope

Provider-published state reaches a host as a `HostEntry`. The entry names the
device it belongs to and carries a provider-signed, host-encrypted envelope. The
lighthouse stores and serves these bytes without being able to read or alter
them.

## Host entry

| Field | Meaning |
| --- | --- |
| `device_key` | Base64 raw Ed25519 device key that may fetch this entry. |
| `host_id` | Provider host row. |
| `revision` | Network revision at which the entry was built. |
| `state_id` | Hex SHA-256 of the envelope ciphertext. |
| `issued_at` | Time the entry was built. |
| `envelope` | The `StateEnvelope` below. |

## Envelope

| Field | Meaning |
| --- | --- |
| `provider_id`, `network_id`, `host_id` | Identity bindings. |
| `device_key` | The same device key as the entry. |
| `revision` | The same revision as the entry. |
| `state_id` | Hex SHA-256 of the ciphertext string's bytes. |
| `ephemeral_public_key` | Base64 raw X25519 ephemeral public key. |
| `nonce` | Base64 12-byte AES-GCM nonce. |
| `ciphertext` | Base64 AES-256-GCM ciphertext of the strict JSON `State`. |
| `signature` | Base64 Ed25519 signature by the provider control-plane key. |

See [`../examples/state.json`](../examples/state.json) for a state document and
[`../examples/`](../examples/) for the fixture set.

## Encryption

The plaintext is the JSON-serialized [state document](state-document.md).

- Recipient: the host's Nebula X25519 public key.
- Key agreement: ephemeral X25519, HKDF-SHA256, salt
  `ephemeral_public || recipient_public`, info `friendsnet-box-v1`.
- Cipher: AES-256-GCM with the transmitted nonce.
- Associated data: `FNSTATEAAD1`, provider ID, network ID, host ID, device key,
  and revision, joined by `\n`.

The ephemeral private key and nonce are derived from the provider master key,
the host ID, and the revision (`friendsnet-state-ephemeral-v1` and
`friendsnet-state-nonce-v1` HMAC labels). Republishing an unchanged revision
therefore reproduces the same envelope and `state_id`; a revision bump changes
both.

## Signature

The provider signs these values joined by `\n` with its control-plane Ed25519
key:

```text
FNSTATE1
<provider_id>
<network_id>
<host_id>
<device_key>
<revision>
<state_id>
<ephemeral_public_key>
<nonce>
<ciphertext>
```

The associated data binds the stable metadata before encryption; the signature
additionally binds the ephemeral key, nonce, ciphertext, and `state_id`.

## Verification

The agent verifies, in order, before decrypting:

1. The entry's `device_key` is its own.
2. `provider_id` and `network_id` match the membership.
3. The envelope's device key and host ID match the entry.
4. The envelope's revision and `state_id` match the entry.
5. `state_id` equals the SHA-256 of the ciphertext.
6. The signature verifies against the pinned control-plane public key.
7. Decryption with the membership's Nebula private key succeeds under the
   associated data.
8. The decrypted state is strict JSON for the same provider and network, and any
   signing key it names equals the pinned one.

Any mismatch is a hard failure. The agent keeps the last known good files and
does not advance its revision.
