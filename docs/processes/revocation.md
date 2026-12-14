# Revocation

Calls: units/fnl/calls/tunnel.md, units/fnl/calls/transfer.md, units/fnl/calls/admin-http.md, units/fnl/calls/cli.md, units/fnd/calls/admin-http.md, units/fnd/calls/cli.md

Revocation exists in three independent forms: a host membership, an unused
invite, and a lighthouse binding. Each removes only its own object and publishes
only what the affected peers need.

## Host revocation

```mermaid
sequenceDiagram
    autonumber
    participant O as Provider operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Revoked host
    participant R as Remaining hosts
    O->>P: fnd host revoke --id host_...
    P->>P: Mark host revoked, add cert fingerprint to blocklist
    P->>P: Bump revision, rebuild entries
    P->>L: cache_update: delete entry, publish blocklist
    L->>L: Delete cached entry
    H->>L: HostAuth purpose=state
    L-->>H: not_found
    R->>L: Fetch newer state
    L-->>R: State with the new blocklist
```

The blocklist is scoped to that network. Every remaining host in the network
writes the fingerprint into that membership's Nebula configuration and keeps
other memberships unchanged. The revoked host keeps running with its last
configuration until it next syncs, at which point it has no entry; its peers stop
accepting its certificate once they apply the blocklist.

There is no central kill switch: a lost device must be revoked at every provider
it joined, or its certificates expire.

## Invite revocation

```mermaid
sequenceDiagram
    autonumber
    participant O as Provider operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    O->>P: fnd invite revoke --id inv_...
    P->>P: Mark revoked, clear one-time private key
    P->>L: cache_update: delete invite hash
    L->>L: Remove published hash
    Note over L: Enrollment for that hash now fails as not_found
```

An invite that is already used cannot be revoked back into use. The invite row
remains for audit and display; its status becomes revoked.

## Lighthouse revocation

```mermaid
sequenceDiagram
    autonumber
    participant O as Operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    O->>P: fnd lighthouse revoke --id lh_...
    P->>L: revoke control message (or one-shot tunnel)
    L->>L: Stop Nebula, close transfer port, drop cache and binding
    L-->>P: acknowledgement
    P->>P: Delete registration, stop advertising endpoint
    Note over P,L: No replacement claim code is minted
```

The lighthouse operator can perform the same shutdown directly:

```bash
fnl revoke --id <binding>
fnl revoke --network family
fnl revoke --all
```

The lighthouse closes only the selected binding and never mints a replacement
URL. The provider side then removes its registration and republishes state
without that endpoint. If the operator revokes first, the provider's registration
remains until the provider revokes it; its tunnel reconnects fail until then.

## What the lighthouse is told

| Revocation | Lighthouse action |
| --- | --- |
| Host | Delete the cached entry; receive the blocklist through the next cache update. |
| Invite | Delete the token hash. |
| Lighthouse | Receive `revoke` and tear the binding down, or apply the operator's local revoke. |

It is never told why a host was revoked, what the device did, or any health
detail. It only stores the latest state and the published invite hashes.

The calls are [../units/fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md),
[../units/fnl/calls/transfer.md](../units/fnl/calls/transfer.md),
[../units/fnl/calls/admin-http.md](../units/fnl/calls/admin-http.md),
[../units/fnl/calls/cli.md](../units/fnl/calls/cli.md),
[../units/fnd/calls/admin-http.md](../units/fnd/calls/admin-http.md), and
[../units/fnd/calls/cli.md](../units/fnd/calls/cli.md).
