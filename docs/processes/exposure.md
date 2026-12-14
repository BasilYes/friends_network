# Exposure

Calls: units/fn/calls/cli.md

Exposure is a local edit and a local render. The owner adds a rule with `fn
expose`, the agent validates it against the last known state and the local
guardrails, and only that membership's Nebula configuration is re-rendered. No
provider call is involved.

## Edit and apply

```mermaid
sequenceDiagram
    autonumber
    participant O as Device owner
    participant A as Agent (fn)
    participant N as Nebula instance
    O->>A: fn expose add --network family --service ssh --port 22 --allow admin
    A->>A: Load expose.yaml and the membership's last known state
    A->>A: Validate protocol, port, denied/allowed lists, groups and hosts
    A->>A: Save expose.yaml in stable order
    A->>A: Render only that membership's firewall
    A->>A: Test config, reload or restart, health-check
    A-->>O: exposure added and applied
```

A validation failure saves nothing and applies nothing: unknown groups, unknown
hosts, out-of-range ports, denied ports, and protocols outside `tcp`, `udp`,
`any`, and `icmp` are all rejected before the file changes.

## Effective policy

- The base firewall drops inbound and outbound by default, allows all outbound,
  and allows inbound ICMP.
- Each exposure appends one inbound rule per allowed group or host.
- Group rules use `group`; `host:<name>` rules use `host`.
- Rules are scoped to one membership and never leak into another membership's
  configuration.

## Removal

```bash
fn expose rm --network family --service ssh
fn expose rm --network family --port 8443
```

Removal re-renders and reloads the affected membership. The local edit is
immediate; there is no provider acknowledgement because none is needed.

## Provider hints

An invite may carry `exposure_hints`. The agent records them on the membership and
`fn join` prints them as advisory, but they never create a rule. A provider
cannot add exposure, change ports, inject DNS, set unsafe routes, or run hooks.

The format is [../shared/expose-format.md](../shared/expose-format.md); the CLI
surface is [../units/fn/calls/cli.md](../units/fn/calls/cli.md).
