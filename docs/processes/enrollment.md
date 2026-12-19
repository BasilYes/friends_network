# Enrollment

Calls: units/fnl/calls/transfer.md, units/fnd/calls/relay-reply.md, units/fn/calls/cli.md

A device redeems an invite through the single lighthouse named in it. The
lighthouse admits the signed preamble, opens a provider stream, and copies an
encrypted acceptance and reply it cannot read. The provider decrypts, enrolls,
and seals the new host entry back. The invite is consumed only on success.

## Happy path

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L as Lighthouse (fnl)
    participant P as Provider (fnd)
    H->>L: HostAuth purpose=enroll, invite_hash
    L->>L: Verify preamble, nonce, published unexpired invite
    L->>P: Open tunnel stream, InviteRelayHeader
    H->>L: SealedBox(InviteAcceptance)
    L->>P: Copy opaque acceptance
    P->>P: Decrypt, verify invite, sign certificate, consume invite
    P-->>L: SealedBox(EnrollmentResult with entry)
    L-->>H: Copy reply
    H->>H: Verify envelope, decrypt state, apply
```

The provider also publishes the new host entry plus the invite deletion to the
designated lighthouse, so a host that loses the reply can fetch the initial entry
from the cache. A host with an existing membership for the same provider/network
is refused locally before any network exchange.

## Invite expired or unknown

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L as Lighthouse (fnl)
    H->>L: HostAuth purpose=enroll, invite_hash
    L->>L: No published hash, or hash expired
    L-->>H: EnrollmentReply error not_found
    Note over H,L: Invite is not consumed
```

The host retries only with a fresh invite. An invite designated for another
lighthouse was never published here, so it fails the same way.

## Provider tunnel down

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L as Lighthouse (fnl)
    H->>L: HostAuth purpose=enroll, valid published hash
    L->>L: No connected provider tunnel for this binding
    L-->>H: EnrollmentReply error unavailable
    Note over H,L: Invite remains usable#59; retry later
```

Cached state keeps being served during the outage; only enrollment waits.

## Provider rejection

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L as Lighthouse (fnl)
    participant P as Provider (fnd)
    H->>L: Preamble and sealed acceptance
    L->>P: Header and opaque acceptance
    P->>P: Reject (used, revoked, expired, conflict, bad acceptance)
    P-->>L: EnrollmentReply sealed with EnrollmentResult error
    L-->>H: Copy reply
    H->>H: Open with Nebula key and report the error
```

A rejected enrollment publishes no host state and leaves the invite in place,
except when the rejection is `used`: the invite was already consumed and cannot
be replayed.

## What each side stores

- **Host:** device key, membership Nebula key, config record, applied state.
- **Lighthouse:** the invite hash until it is deleted, the resulting cached host
  entry, and the binding. Never the token or the acceptance plaintext.
- **Provider:** device and host rows, the consumed invite, and the published
  entry. The one-time invite private key is cleared after success.

The transfer call is [../units/fnl/calls/transfer.md](../units/fnl/calls/transfer.md),
the provider end is [../units/fnd/calls/relay-reply.md](../units/fnd/calls/relay-reply.md),
the device command is [../units/fn/calls/cli.md](../units/fn/calls/cli.md), and
the invite format is [../shared/invite-token.md](../shared/invite-token.md).
