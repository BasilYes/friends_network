# State document

A `State` is one network's typed, revisioned view for one host. It is
provider-authored and device-independent: it contains no paths, devices, ports,
DNS, firewall, routes, or hooks.

## Fields

Identity and trust:

- `api_version` — `"1"`.
- `provider_id`, `provider_name`.
- `network_id`, `network_name`.
- `control_plane_fingerprint` and `control_plane_public_key` — the provider's
  current signing identity.
- `allowed_cidrs` — the network's IPv6 and IPv4 prefixes.

Policy:

- `groups_catalog` — every group a network defines.
- `hosts` — names of current, non-revoked hosts in the network. `fn expose`
  validates `host:` rules against this list.

Membership (the receiving host):

- `membership.host_id`, `membership.device_id`, `membership.host_name`.
- `membership.overlay_ips`, `membership.groups`.
- `membership.cert_pem`, `membership.ca_bundle_pem`.
- `membership.blocklist`, `membership.cert_fingerprint`.
- `membership.not_before`, `membership.not_after`.

Discovery and transport:

- `lighthouses[]` — instance ID, overlay addresses, public underlay, groups, and
  transfer port.
- `transfer_endpoints[]` — every advertised lighthouse transfer address for
  state-sync failover, each with its lighthouse instance ID.
- `revision` — the network's monotonically increasing revision.

The machine-readable example is [`../examples/state.json`](../examples/state.json).

## Invariant: no device-local fields

The state deliberately excludes everything the device owns. These fields do not
exist in the document, and strict decoding rejects them if a peer adds them:

- filesystem paths
- TUN device name or MTU
- listen host or port
- DNS settings
- unsafe routes
- hooks or commands
- firewall or exposure rules

Device-local policy lives in `config.json` and `expose.yaml` under the agent
directory. Provider exposure hints are advisory fields on the invite, not state.

## Revision

Each network has one revision counter. A change that affects every host — group
catalog changes, CA rotation, a new host, revocation, lighthouse or endpoint
changes, renewal — bumps the revision and republishes every host entry at the new
revision. The agent applies only a strictly newer revision than the one it holds.
All lighthouses for the network serve entries carrying the same revision.

## Validation

Before applying anything, the agent requires matching API version, provider ID,
network ID, and a non-empty control-plane fingerprint. It parses every allowed
CIDR and requires at least one. Every membership address and every lighthouse
overlay address must fall inside an allowed CIDR. Every transfer endpoint must
have a non-empty address. The V1 address shapes and allocation rules are in
[overlay-addressing.md](overlay-addressing.md).
