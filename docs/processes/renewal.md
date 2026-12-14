# Renewal and expiry recovery

Calls: units/fnl/calls/tunnel.md, units/fnl/calls/transfer.md

The provider owns every host's public key, so it renews certificates without a
host request. A renewal is a normal network revision bump published to every
lighthouse; the agent applies it like any other newer state.

## Scheduled renewal

```mermaid
sequenceDiagram
    autonumber
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Host (fn)
    P->>P: Minute pass: certificate at or below 50 percent
    P->>P: Re-sign same key, name, addresses, groups
    P->>P: Bump network revision, rebuild entries
    P->>L: cache_update delta revision N
    L->>L: Apply atomically
    H->>L: HostAuth purpose=state
    L-->>H: HostEntry revision N
    H->>H: Verify, decrypt, stage, test, swap, reload
```

The new certificate keeps `NotBefore` one minute in the past and caps `NotAfter`
at the CA's expiry. Existing tunnels survive when addresses and curve are
unchanged. An address-family change triggers a restart and an interruption
report on the next health check.

## Expiry recovery

```mermaid
sequenceDiagram
    autonumber
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Host (fn)
    P->>P: Stored certificate already expired
    P->>P: Reissue without a new invite
    P->>L: cache_update delta revision N
    H->>L: HostAuth purpose=state
    L-->>H: HostEntry revision N
    H->>H: Apply and reconnect
```

This covers a laptop that was offline past its certificate lifetime. It recovers
when it next reaches a lighthouse; no provider call is involved.

## Host behavior

- The agent applies only a strictly newer revision.
- A failed config test, reload, or health check restores the previous files and
  reverts to the last known good instance.
- The agent never requests renewal and never contacts the provider.
- `fn status` warns inside the configured expiry window.

## Lighthouse certificates

A lighthouse is a host in its network. The provider renews its certificate on the
tunnel session (and on a periodic check) and sends a fresh `provision`. If the
lighthouse rejects the renewal, it keeps its last known good configuration and
reports the failure without closing the tunnel.

The calls are [../units/fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md) and
[../units/fnl/calls/transfer.md](../units/fnl/calls/transfer.md). Agent storage is
[../units/fn/state.md](../units/fn/state.md).
