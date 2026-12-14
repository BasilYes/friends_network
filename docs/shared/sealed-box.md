# Sealed boxes

A sealed box is X25519, HKDF-SHA256, and AES-256-GCM with the ephemeral public
key, nonce, and ciphertext carried in the clear. It is the only encryption shape
the protocol uses; every use has its own associated data.

## Shape

```json
{
  "ephemeral_public_key": "base64 raw X25519 key",
  "nonce": "base64 12-byte AES-GCM nonce",
  "ciphertext": "base64 AES-256-GCM ciphertext and tag"
}
```

## Construction

1. Generate or supply an X25519 ephemeral private key.
2. Compute `shared = X25519(ephemeral_private, recipient_public)`.
3. Derive a 32-byte key with HKDF-SHA256:
   - IKM: `shared`
   - salt: `ephemeral_public || recipient_public`
   - info: `friendsnet-box-v1`
4. Encrypt with AES-256-GCM using the 12-byte nonce and the caller's associated
   data.
5. Emit the ephemeral public key, nonce, and ciphertext.

The recipient recomputes the same shared secret from its private key and the
transmitted ephemeral public key, so no key material travels beyond the
ephemeral public key.

## Associated data by use

| Use | Associated data |
| --- | --- |
| Invite acceptance (host → provider) | `FNACCEPT1`, provider ID, network ID, invite hash, joined by `\n` |
| Enrollment result (provider → host) | `FNENROLLRESULT1`, device key, joined by `\n` |
| Cached state (provider → host) | `FNSTATEAAD1`, provider ID, network ID, host ID, device key, revision |

The invite acceptance uses the invite audience, so a box cannot be moved to
another provider, network, or invite. The enrollment result adds the device key
so the opening host is the one the provider enrolled. The cached state shape is
documented in [state-envelope.md](state-envelope.md).

## Uses

- **Invite acceptance.** The host encrypts an `InviteAcceptance` to the invite's
  one-time X25519 public key. Only the provider holds the matching private key,
  which it stores encrypted with the master key until enrollment succeeds.
- **Enrollment reply.** The provider encrypts an `EnrollmentResult` to the host's
  Nebula X25519 public key. The result contains the initial `HostEntry` or a
  typed error.
- **Cached state.** The provider encrypts the serialized `State` to the host's
  Nebula public key and signs the envelope metadata separately.

## Failure behavior

A box with a wrong recipient key, wrong associated data, modified ciphertext, or
malformed nonce fails closed: the recipient rejects the document and applies
nothing. The sender's identity is established separately — by the host preamble
for acceptances, by the provider's Ed25519 signature for cached state.
