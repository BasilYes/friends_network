# State publication

Calls: units/fnl/calls/tunnel.md, units/fnl/calls/transfer.md

State moves in one direction: the provider publishes revisioned cache updates to
each lighthouse over the provider tunnel, and hosts fetch the latest entry from
any advertised transfer endpoint. A delta carries changes; a snapshot replaces a
binding's tables and converges it after a reconnect.

## Publication

```mermaid
sequenceDiagram
    autonumber
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Host (fn)
    P->>P: State or lifecycle change, bump network revision
    P->>P: Build per-host entries and per-lighthouse invite lists
    P->>L: cache_update delta revision N
    L->>L: Validate provider/network and revision ordering
    L->>L: Apply puts and deletes atomically
    H->>L: HostAuth purpose=state
    L-->>H: HostEntry revision N
    L->>P: host_observed
    P->>P: Update last seen and applied revision
```

An update is scoped to the binding that owns the tunnel. Entries, invites,
observations, and revision counters never cross bindings. The lighthouse stores
one entry per device key and no history.

## Ordering

- An older revision is ignored.
- An equal revision is accepted when consistent.
- An equal revision with a different `state_id` for the same device rejects the
  whole update.

The reject is atomic: nothing from the update is applied.

## Snapshot on reconnect

```mermaid
sequenceDiagram
    autonumber
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    P->>L: CONNECT /tunnel + provision
    L-->>P: ProvisionResult ok
    P->>L: cache_update snapshot revision N
    L->>L: Replace host and invite tables
    L-->>P: ProvisionResult ok
```

The provider sends a full per-host resync on every connection, so a missed delta
or a lighthouse restart converges without operator action. The cache survives a
provider outage, and hosts keep fetching the last published entry.

## Endpoint failover

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L1 as Lighthouse A
    participant L2 as Lighthouse B
    H->>L1: HostAuth purpose=state
    L1--xH: transport failure
    H->>L2: HostAuth purpose=state
    L2-->>H: HostEntry revision N
    H->>H: Record successful endpoint, replace endpoint list
```

The state lists every advertised endpoint for the network. The agent tries them
in order and records which one succeeded. A newer endpoint list from the state
replaces the local list, so adding or removing a lighthouse propagates without a
new invite.

## What the lighthouse can see

It sees the ciphertext, the device key, the host ID, the revision, and the time of
a successful fetch. It cannot decrypt the state, forge a signature, or learn
membership policy. See [../shared/state-envelope.md](../shared/state-envelope.md)
and [../shared/state-document.md](../shared/state-document.md).

The calls are [../units/fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md) and
[../units/fnl/calls/transfer.md](../units/fnl/calls/transfer.md).
