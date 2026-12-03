# Process — policy change

Opening or closing one inbound port on one host, safely enough that a bad rule cannot take the tunnel down.

## Trigger and outcome

**Trigger:** the host's owner runs `fnet policy allow` or `fnet policy deny`.

**Success:** the rule is persisted, the running Nebula config enforces it, the change is audited, and `policy list` shows the rule set that is actually live. On any failure the host keeps serving the previous config.

## Steps

1. Owner submits a rule: group, protocol, port, action.
2. Service validates it before touching disk — protocol in `{tcp,udp,icmp}`, port in range, group non-empty and present among groups actually signed into certificates in this network.
3. Service writes the row, then renders the full config to a temporary file.
4. Service validates the rendered config with `nebula -test`; a non-zero exit aborts the change.
5. Service renames the temporary file over the live config, then issues `nebula ctl reload`.
6. On reload failure the previous config is restored and reloaded; the command exits non-zero with Nebula's own message.
7. Service writes the audit row and reports the resulting rule set size.
8. Owner verifies with `policy list`, which compares stored rows against the running config and reports drift rather than hiding it.

## Sequence

```mermaid
sequenceDiagram
    autonumber
    actor Owner
    participant CLI as owner fnet cli
    participant SVC as owner fnet service
    participant NB as nebula process

    Owner->>CLI: policy allow --group friend --tcp 445
    activate CLI
    CLI->>SVC: policy.allow
    activate SVC
    SVC->>SVC: validate protocol, port, group against signed certs
    alt invalid rule
        SVC--xCLI: reject, nothing written
        CLI--xOwner: error naming the field
    else valid
        SVC->>SVC: insert row and render config to config.yaml.new
        SVC->>NB: nebula -test -config config.yaml.new
        alt config invalid
            NB-->>SVC: non-zero exit
            SVC->>SVC: discard .new, keep live config
            SVC--xCLI: error with Nebula message
            CLI--xOwner: change not applied
        else config valid
            SVC->>SVC: rename .new over config.yaml
            SVC->>NB: nebula ctl reload
            alt reload fails
                NB-->>SVC: error
                SVC->>SVC: restore previous config and reload
                SVC--xCLI: error with Nebula message
                CLI--xOwner: change not applied
            else reload ok
                SVC->>SVC: write audit row
                SVC-->>CLI: rule active, N rules total
                CLI-->>Owner: done
            end
        end
    end
    deactivate SVC
    deactivate CLI
```

## API methods used

None over HTTP. This process is entirely local to `owner fnet service`: it edits the policy store, renders the config, and reloads its own Nebula process. No network call is made, and the public listener is not involved — which is what makes remote administration impossible rather than merely discouraged.

The only interface involved is IPC: `owner fnet cli` sends `policy.allow` / `policy.deny` / `policy.list` over the local socket ([ipc.md](../../units/0001%20friends-network/service/ipc.md)).

## Requirements

| Property | Target | Consequence if missed |
|---|---|---|
| Apply time (command to enforced) | under 2 seconds on a local host | The owner re-runs the command and creates a duplicate rule |
| Failed change | zero disruption: old config keeps serving | A typo closes the tunnel and locks the owner out of their own host |
| Validation order | schema, then `nebula -test`, then reload | An invalid config reaches disk and Nebula starts failing on next reset |
| Audit completeness | one row per change, including no-ops | Cannot answer "when did this port open, and who opened it" |
| Drift detection | `policy list` compares rows to running config | Rows and reality disagree silently after a hand-edit |

## Failure modes

- **Duplicate rule** — unique index makes it one row; the command reports "already allowed" rather than failing.
- **Group typo** — no certificate carries that group, so the rule is rejected up front instead of matching nothing forever.
- **Reload succeeds but the peer's old connection persists** — conntrack keeps established flows; the command says so when a rule is removed.
- **Removing the ICMP rule** — allowed, with a warning that reachability can no longer be verified by ping.
- **Config edited by hand** — detected at next render and overwritten, with a log line naming the drift.

## Open decisions

- **Decided 2026-12-02:** the seeded rule covers ICMP and ICMPv6 in one `proto: icmp` entry, because Nebula matches both protocol numbers against the same rule bucket.
- `TBD(owner)` Whether a rule may name a source host rather than a group.
- `TBD(owner)` Port ranges: one row per port, or a range column.
