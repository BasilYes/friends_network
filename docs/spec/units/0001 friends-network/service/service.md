# friends-network — service

## Purpose

Orchestrates Nebula networks for a closed group: enrolls a new device into one or more networks, issues and rotates host certificates, and keeps membership consistent across the group. It must never be the thing that holds a host private key.

## Distribution

- Artefact: `TBD(owner)` — single binary, container, or package per platform.
- Runtime: `TBD(owner)` — depends on the implementation language decision.
- Exposed ports and protocols: `TBD(owner)` — none if it is a local CLI, one if a control API exists.
- Configuration surface: `TBD(owner)` — expected to be a declarative desired-state file per network.
- Resource expectation: small; this is a control-plane tool, not a data path component.

## API

One public listener on the lighthouse, with a distinct method per purpose:

- `bootstrap` — unauthenticated inbound from the owner's PC; returns or accepts the lighthouse identity exchange.
- `enroll` — unauthenticated inbound from a friend's device; accepts a public key plus an invite token, relays to the signing host.
- `relay` — the overlay-side channel between lighthouse and the signing host.

Nothing is inferred from the caller: every method validates its own credential and refuses otherwise. `TBD(owner)` wire format and method names.

## Firewall generation

Every generated config starts with **deny-all inbound except ICMP from hosts in the same network**, unrestricted outbound, conntrack on. The ICMP rule exists so a new device can be verified with `ping` before any service is opened; it is a diagnostic, never a claim that the host is reachable for real work. Opened TCP/UDP ports come only from the host's policy store, each with the rule that opened it and the timestamp. `status` must show the open (or empty) list, because "tunnel up, nothing but ping" is the intended default and must not look like a failure. Editing that policy is `000003`, not this unit's bootstrap path.

## Dependencies

- Upstream: `nebula`, `nebula-cert` binaries — required, version pinned.
- Upstream: our own CA private key holder — required for any signing operation; the failure mode when it is unavailable must be explicit ("cannot enroll", not "enrolled without a certificate").
- Upstream: our own lighthouses (`TBD(owner)` count and hosting) — a network with no reachable lighthouse cannot form, so their availability is a hard dependency, not an optimisation. Each lighthouse holds a static global IP, as Nebula requires.

## Non-functional requirements

| Property | Target | Measured by | Owner |
|---|---|---|---|
| Enrollment time (new device, end to end) | TBD(owner) | timed dry run on a clean device | TBD(owner) |
| Rotation without connectivity loss | zero dropped tunnels during rotation | continuous ping across rotation | TBD(owner) |
| Certificate lifetime / rotation lead time | TBD(owner) | certificate validity window | TBD(owner) |
| Concurrent networks per device | TBD(owner) — "multiple" needs a number | config count on a test device | TBD(owner) |
| Uptime | TBD(owner) — relevant only if a control service exists | probe | TBD(owner) |

## Open decisions

- **Decided 2026-12-01:** self-hosted CA and lighthouses. No third-party API in the trust path.
- **Decided 2026-12-01:** one CA per network, one network per person. This unit must be able to hold membership in several networks whose CAs it does not control, and must never require another person's CA private key.
- `TBD(owner)` CA key custody and signing location: each owner signs on his own machine, or one instance holds every CA key.
- `TBD(owner)` Enrollment transport between two owners, given there is no central service to mediate.
- `TBD(owner)` Central orchestrator with device agents, versus a local tool each person runs.
- `TBD(owner)` Language and runtime.
- `TBD(owner)` How a friend proves who they are when enrolling a device (invite code, SSO, manual approval by the owner).
