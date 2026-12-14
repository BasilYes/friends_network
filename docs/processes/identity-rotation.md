# Identity rotation

Calls: units/fnd/calls/admin-http.md, units/fnd/calls/cli.md

The provider's control-plane identity is the Ed25519 key and certificate that
sign cached state and authenticate outbound tunnels. Rotating it replaces the
trust anchor itself, so every pinned peer must learn the new one.

## Rotation

```mermaid
sequenceDiagram
    autonumber
    participant O as Provider operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Host (fn)
    O->>P: fnd identity rotate
    P->>P: Generate new control-plane key and certificate
    P->>P: Revoke every unused invite, clear their keys
    P->>L: Best-effort delete published invite hashes (old tunnel)
    P->>P: Persist the new identity
    P-->>O: New fingerprint
    Note over L: Registration pinned to the old identity must be re-claimed
    Note over H: Old signing key can no longer verify new state
```

The deletion publication is bounded and best-effort so an unreachable lighthouse
cannot block rotation. It travels over the old tunnels, which are still valid at
that moment.

## Effects

| Peer | Effect |
| --- | --- |
| Unused invites | Revoked; their one-time keys cleared. |
| Invite links in circulation | Unusable; a new invite is required. |
| Lighthouse registrations | Pinned to the old provider certificate. They must be removed and re-claimed with a fresh claim code. |
| Enrolled devices | Their provider record pins the old signing key; newly published state fails verification until the new fingerprint and key are distributed through a trusted channel and the device re-enrolls. |
| Audit log | Records `identity.rotate` with the new fingerprint. |

The new fingerprint must be distributed out of band: print it with `fnd identity
show` and compare it on the device before re-enrollment. An invite itself also
carries the signing key and fingerprint, but a user who does not verify them is
trusting the link, not the provider.

## What does not change

- Network IDs, CAs, host certificates, and overlay addresses.
- The provider's database and master key; the new private key is encrypted with
  the same master key.
- Lighthouse instance IDs and transfer ports.

## Recovery

There is no automatic trust-anchor update. The operator re-claims each lighthouse
and issues fresh invites; each device confirms the new control-plane fingerprint
and CA fingerprint before enrolling. Devices that do not re-enroll keep their last
known good configuration but cannot accept newly published revisions.

The calls are [../units/fnd/calls/admin-http.md](../units/fnd/calls/admin-http.md)
and [../units/fnd/calls/cli.md](../units/fnd/calls/cli.md).
