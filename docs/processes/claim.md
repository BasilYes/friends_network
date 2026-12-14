# Claim

Calls: units/fnl/calls/claim.md, units/fnl/calls/admin-http.md, units/fnl/calls/cli.md, units/fnd/calls/admin-http.md, units/fnd/calls/cli.md

A lighthouse starts unbound. The operator mints a single-use claim URL, the
provider posts it over mutual TLS, and the lighthouse binds the provider network
to the instance with one transfer port and one UDP port. The provider then opens
the binding's tunnel and provisions it.

## Happy path (approval disabled)

```mermaid
sequenceDiagram
    autonumber
    participant O as Lighthouse operator
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    O->>L: fnl claim code
    L-->>O: friendsnet-lighthouse://claim?host&port&pin&code
    O-->>P: share claim URL
    P->>L: TLS pin check, POST /v1/claim
    L->>L: Verify cert, code hash, no duplicate binding
    L->>L: Allocate transfer port and UDP port, persist binding
    L-->>P: ClaimResponse with endpoint and underlay
    P->>L: CONNECT /tunnel + provision
    L->>L: Validate, write nebula/<binding>/, start Nebula
    L-->>P: ProvisionResult ok
```

A successful claim clears the claim code. The provider stores a local
registration row and the lighthouse instance ID; the instance ID is what appears
on the wire in endpoints, state, and host preambles.

## Approval mode

```mermaid
sequenceDiagram
    autonumber
    participant P as Provider (fnd)
    participant L as Lighthouse (fnl)
    participant O as Lighthouse operator
    P->>L: POST /v1/claim
    L->>L: Hold pending claim, answer nothing yet
    O->>L: fnl claim ls
    O->>L: fnl claim accept ID
    L->>L: Allocate ports and persist binding
    L-->>P: ClaimResponse approved
    P->>L: CONNECT /tunnel + provision
```

A rejection answers `forbidden`, clears the code, and creates no binding. A
timeout answers `unavailable`. An allocation failure during approval reaches the
provider as a typed error, not as a silent hang.

## Rejections

| Situation | Result |
| --- | --- |
| No active claim code | `403 forbidden` |
| Wrong code | `403 forbidden` |
| Expired code | `410 expired`, code cleared |
| Network already bound | `409 conflict`, existing binding untouched |
| Port range exhausted | `503 unavailable` |
| Too many attempts | `429 rate_limited` |
| Approval timed out | `408 unavailable` |

## Binding persistence

The binding records the provider, network, control-plane fingerprint, transfer
port and address, UDP port, claim ID, approval time, provisioning flag, and cache.
It survives restarts. The provider records the endpoint, underlay, UDP port,
certificate, and its own tunnel state.

## Multiple claims

One instance can serve several bindings. Each claim takes the next free transfer
and UDP port from its range. A provider can register the same lighthouse instance
for two of its networks; each registration has its own local ID, endpoint,
underlay, port, certificate, and tunnel. A second claim for a network already
bound to the instance is refused without disturbing the first.

The claim call is [../units/fnl/calls/claim.md](../units/fnl/calls/claim.md);
operator surfaces are [../units/fnl/calls/cli.md](../units/fnl/calls/cli.md),
[../units/fnl/calls/admin-http.md](../units/fnl/calls/admin-http.md),
[../units/fnd/calls/cli.md](../units/fnd/calls/cli.md), and
[../units/fnd/calls/admin-http.md](../units/fnd/calls/admin-http.md).
