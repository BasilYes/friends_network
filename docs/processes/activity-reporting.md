# Activity reporting

Calls: units/fnl/calls/tunnel.md

The provider's only view of a device is the lighthouse's observation of a
successful state fetch. The lighthouse records the latest observation per host and
sends it over the provider tunnel, where the provider applies it only within the
tunnel's own network.

## Observation flow

```mermaid
sequenceDiagram
    autonumber
    participant H as Host (fn)
    participant L as Lighthouse (fnl)
    participant P as Provider (fnd)
    H->>L: HostAuth purpose=state
    L-->>H: HostEntry
    L->>L: Record device key, host ID, revision, time
    L->>L: Keep latest observation per host for this binding
    L->>P: host_observed over the binding's tunnel
    P->>P: Accept only if host belongs to the tunnel's network and key matches
    P->>P: Update last seen and applied revision
```

Observations made while the provider is disconnected stay in the lighthouse cache
and are delivered on reconnect. The lighthouse batches them, one latest per host.

## Binding restriction

An observation is bound to the tunnel that carried it. The provider looks up the
host, requires the host's network to equal the tunnel's network, requires the
host not to be revoked, and requires the observation's device key to equal the
device's registered key. Anything else is ignored, so one binding can never update
another network's state.

## What is reported

- Device key, host ID, served revision, observation time.
- Nothing else: no Nebula instance state, handshake details, exposure rules, or
  agent health payloads.

## Provider view

`fnd host ls` shows the last observation time and the applied revision. A host is
shown as stale after `stale_after_seconds` without an observation (default 7200,
two hours), and the expiry warning window is separate (`expiry_warn_days`,
default 14). Detailed health stays local to `fn status`.

The call is [../units/fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md); the
message shape is in
[../shared/tunnel-messages.md](../shared/tunnel-messages.md).
