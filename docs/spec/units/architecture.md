# Units and inter-unit architecture

## Topology

One unit today: `0001 friends-network`. No inter-unit transport exists or is specified.

| Unit | Distribution | Talks to |
|---|---|---|
| `0001 friends-network` | `TBD(owner)` — the orchestrator plus whatever it must place on a device | Nebula hosts and lighthouses it manages; `TBD(owner)` CA signing path |

## Diagram naming convention

Every process diagram names participants as `<owner> <unit type>` — `owner fnet`, `friend fnet`, `lighthouse fnet`. The unit type tells the reader what kind of component runs there; the owner prefix tells whose it is.

The owner prefix is required when two or more units of the same type take part in one process, because that is the only case where the reader must distinguish them. When a process involves a single `fnet`, `fnet` alone is enough — and `owner fnet` is still correct, just more specific than the process needs.

Only running units are participants. A file is never an actor: the CA key, a rendered config and the SQLite file appear as self-directed steps on the unit that reads them (`PC->>PC: nebula-cert sign -in-pub`), never as their own lifeline.

Separate processes of the same unit are separate participants, qualified by their process role: `owner fnet cli` and `owner fnet service`. A person talks to the CLI, the CLI talks to the service over the local socket, and only the service touches state. Collapsing them into one lifeline hides the boundary that keeps the CLI from owning the CA.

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
