# Units and inter-unit architecture

## Topology

One unit today: `0001 friends-network`. No inter-unit transport exists or is specified.

| Unit | Distribution | Talks to |
|---|---|---|
| `0001 friends-network` | `TBD(owner)` — the orchestrator plus whatever it must place on a device | Nebula hosts and lighthouses it manages; `TBD(owner)` CA signing path |

## Contracts

Not applicable while a single unit exists. When a second unit appears, each pair gets: protocol, message shape, versioning rule, timeout, retry and idempotency expectations.

## Failure and degradation

Not applicable yet. The single unit's own failure modes belong in its process specs.

## Split trigger

Create a new unit when any of these becomes true, not before:

1. A second executable is required — e.g. a desktop or mobile client that talks to a control service, or an agent that must run on every friend's device while the orchestrator runs centrally.
2. A component needs its own scaling or availability profile different from the rest.
3. A security boundary demands it: signing authority must not share a process with anything user-facing.

Trigger 3 is the likely one here. The CA signing path is the first candidate to be isolated, because co-locating it with an internet-facing API is how CA keys get stolen.
