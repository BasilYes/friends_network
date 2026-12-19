# CA rotation

Calls: units/fnl/calls/tunnel.md, units/fnd/calls/admin-http.md, units/fnd/calls/cli.md

Nebula has no intermediate CA chaining, so rotation is a trust-bundle rollover:
a successor CA is created, both CAs are trusted during an overlap window, new
certificates are signed by the successor, and the predecessor is retired only
after nothing live depends on it.

## Rotation

```mermaid
sequenceDiagram
    autonumber
    participant O as Provider operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant H as Host (fn)
    O->>P: fnd ca rotate --network family
    P->>P: Generate successor, mark old as predecessor
    P->>P: Trust bundle = predecessor + successor
    P->>P: Bump revision
    P->>L: cache_update delta
    L->>L: Apply entries with the new bundle
    H->>L: Fetch newer state
    L-->>H: Membership with both CAs
    H->>H: Apply bundle#59; future certificates use the successor
```

New and renewed host certificates are signed by the successor immediately. The
bundle keeps the predecessor so certificates it signed keep validating. The
lighthouse provisioning payload carries the same bundle, so the lighthouse's own
Nebula instance also trusts both.

## Retirement

```mermaid
sequenceDiagram
    autonumber
    participant O as Provider operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    O->>P: fnd ca retire --network family
    P->>P: Count live hosts signed by the predecessor
    alt predecessor still signs live hosts
        P-->>O: Refuse and name the dependent hosts
    else no live dependency
        P->>P: Mark predecessor retired, bundle = active only
        P->>P: Bump revision
        P->>L: cache_update delta
        L->>L: Serve the smaller bundle
    end
```

Retirement is refused while any non-revoked host certificate is signed by the
predecessor. Revoking those hosts or waiting for their renewal clears the
dependency. A retired CA is never used to sign anything again.

## What hosts receive

- On rotation: a state whose `membership.ca_bundle_pem` contains both CAs.
- On retirement: a state whose bundle contains only the active CA.
- Either change bumps the network revision and therefore republishes every host
  entry, whether or not that host's own certificate changed.

## Operational rules

- Rotation is manual (`fnd ca rotate` or the console). There is no automatic
  rotation.
- Every host must sync during the overlap window and receive a successor-signed
  certificate before the predecessor is retired.
- An expired CA refuses new signatures; rotation does not revive it.
- `fnd ca ls` shows status and validity for every generation.

The calls are [../units/fnl/calls/tunnel.md](../units/fnl/calls/tunnel.md),
[../units/fnd/calls/admin-http.md](../units/fnd/calls/admin-http.md), and
[../units/fnd/calls/cli.md](../units/fnd/calls/cli.md).
