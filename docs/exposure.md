# Device exposure

Exposure is device-owned. Providers supply identity, groups, and lighthouses;
they cannot open ports, set paths, choose TUN devices, inject DNS, configure
unsafe routes, or run hooks. Provider-supplied exposure hints are recorded but
never applied without an explicit local action.

## Syntax

`expose.yaml` is the source of truth:

```yaml
expose:
  - network: family
    service: ssh
    port: 22
    proto: tcp
    allow: [admin]
  - network: family
    service: syncthing
    port: 22000
    proto: tcp
    allow: [friends]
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

`network` accepts the network name, `provider/network`, or the network ID.
Entries prefixed with `host:` match a specific host; all other entries name a
provider group. Group names are validated against the provider catalog and host
names against the provider's known host list.

## CLI

```bash
fn expose ls
fn expose add --network family --service ssh --port 22 --proto tcp --allow admin
fn expose add --network family --service web --port 8443 --allow host:alice-phone
fn expose rm --network family --service ssh
fn expose rm --network family --port 8443
```

Edits round-trip through YAML and take effect by re-rendering only that
membership's configuration.

## Rendered policy

Every membership starts with:

```yaml
firewall:
  inbound_action: drop
  outbound_action: drop
  outbound:
    - { port: any, proto: any, host: any }
  inbound:
    - { port: any, proto: icmp, host: any }
```

Each exposure appends one inbound rule per allowed group or host. A rule for one
network is never written into another network's config. Group rules use
`group`/`groups`; host rules use `host`.

## Guardrails

- Ports must be 1-65535.
- A local denied-port list always wins.
- An optional allowed-port list restricts what may be exposed.
- Unknown groups, unknown hosts, and unsupported protocols are rejected with a
  clear error and no partial configuration is applied.
- `fn status` lists effective rules for the owner. Providers do not receive
  exposure or health details; they see only lighthouse-observed activity.
