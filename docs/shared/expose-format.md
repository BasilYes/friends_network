# Exposure format

`expose.yaml` is device-owned policy. It is the only source of truth for
inbound exposure; provider hints are recorded on the invite and never applied
without a local edit.

## Syntax

```yaml
expose:
  - network: family
    service: ssh
    port: 22
    proto: tcp
    allow: [admin]
  - network: bob/lab
    service: grafana
    port: 3000
    proto: tcp
    allow: [lab]
  - network: family
    service: laptop
    port: 8443
    proto: tcp
    allow: ["host:alice-phone"]
```

The document has one list, `expose`, of entries:

| Field | Meaning |
| --- | --- |
| `network` | Which membership the rule belongs to. |
| `service` | A label for the owner; it does not affect rendering. |
| `port` | Destination port, 1–65535. |
| `proto` | `tcp` (default), `udp`, `any`, or `icmp`. |
| `allow` | One or more groups (bare names) or hosts (`host:<name>`). |

The fixture is [`../examples/expose.yaml`](../examples/expose.yaml).

## Network matching

An entry belongs to a membership when `network` equals any of:

- the network name (`family`),
- `provider/network` (`alice/family`),
- the network ID (`nw_...`).

Only matching entries are rendered into that membership's Nebula configuration.
A rule for one network is never written into another network's config.

## Allow entries

- A bare name is a provider group. It must exist in the state's
  `groups_catalog`; the rendered rule uses `group`.
- `host:<name>` names a specific host. It must be the membership's own host name
  or a name in the state's `hosts` list; the rendered rule uses `host`.
- A rule with no allow entries is invalid.

## Validation and guardrails

`fn expose add` and every state application validate the whole file before
saving or rendering:

- `network` must be non-empty, the port must be in range, and the protocol must
  be one of the four values.
- The local `denied_ports` list always wins.
- When `allowed_ports` is non-empty, only those ports may be exposed.
- An unknown group, unknown host, unsupported protocol, or empty allow list is
  an error.
- Validation is all-or-nothing: no partial configuration is written or applied.
- `fn expose` edits round-trip through YAML in a stable order and re-render only
  the affected membership.

## Rendered policy

Every membership starts from the same base firewall:

```yaml
firewall:
  inbound_action: drop
  outbound_action: drop
  outbound:
    - { port: any, proto: any, host: any }
  inbound:
    - { port: any, proto: icmp, host: any }
```

Each exposure adds one inbound rule per allowed group or host:

```yaml
    - { port: 22, proto: tcp, group: "admin" }
    - { port: 8443, proto: tcp, host: "alice-phone" }
```

The provider cannot add exposure, paths, TUN, DNS, unsafe routes, hooks, or
firewall rules. `fn status` shows the effective rules to the device owner;
providers see only lighthouse-observed fetch activity.
