# Design

## Context

See `proposal.md` - Why. `RandomPrefixes` runs during network creation and its
result is stored in `networks.prefix_v4` / `networks.prefix_v6`. The network CA is
created over those prefixes, and host and lighthouse certificates are issued
from them. Some existing networks may already have public IPv4 prefixes.

## Goals / Non-Goals

**Goals:**

- Keep newly generated overlay prefixes inside private address space.
- Preserve the existing prefix shape (`/64` IPv6, `/24` IPv4), uniqueness check,
  provider state shape, and API behavior.

**Non-Goals:**

- Renumbering existing networks or rotating their CAs.
- Using `172.16.0.0/12` or `192.168.0.0/16` for IPv4.
- Changing how host or lighthouse addresses are allocated inside a network.

## Decisions

- **IPv4 range:** fix the first octet at `10` and randomize the second and third
  octets, producing a random `/24` inside `10.0.0.0/8`. Alternative: choose among
  all RFC 1918 ranges; rejected because the requirement names `10.0.0.0/8` and a
  single range keeps the rule simple.
- **IPv6 range:** fix the first octet at `0xfd` and randomize the remaining 56
  bits in the `/64` (40-bit global ID plus 16-bit subnet). Alternative:
  randomize across `fc00::/7`; rejected because the requirement is specifically
  `fd00::/8`.
- **No existing-network migration:** rewriting a stored prefix would invalidate
  the network CA, issued host certificates, lighthouse mappings, and agent
  state. Operators can delete and recreate a network that has no hosts.
- **Keep the uniqueness loop and generated prefix lengths:** downstream code
  already expects `/64` and `/24`, so no additional changes are needed.

## Risks / Trade-offs

- [Existing public-prefix networks remain unchanged] → Document that only new
  networks use private ranges; renumbering is explicitly out of scope.
- [IPv4 space is smaller than public space] → `10.0.0.0/8` still provides 65,536
  possible `/24`s, and the existing uniqueness retry/rejection handles collisions.
- [`fd00::/8` has fewer random bits than `fc00::/7`] → The remaining 56 random
  bits still give effectively unique `/64` prefixes for independent networks.

## Migration Plan

Deploy the new provider binary; new networks use private prefixes immediately.
No database migration is required. Rollback is a binary rollback and does not
affect existing network data.
