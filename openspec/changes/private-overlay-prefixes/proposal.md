# Proposal

## Why

Provider-created networks can currently receive a public IPv4 prefix such as
`14.178.0.0/24` because the prefix generator deliberately avoids private
ranges. Overlay addresses in public space can collide with real internet
destinations and be dropped or routed incorrectly. Nebula networks should only
use private overlay address space.

## What Changes

- Generate the IPv4 `/24` inside `10.0.0.0/8` instead of arbitrary public
  space.
- Generate the IPv6 `/64` inside `fd00::/8`, retaining random global-ID and
  subnet bits.
- Add regression coverage proving generated prefixes stay inside those private
  bounds and are randomized.
- Document the private prefix ranges.
- Existing networks keep their stored prefixes; no migration or renumbering is
  performed.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `overlay-addressing`: The random prefix generation requirement is tightened
  so IPv6 prefixes stay inside `fd00::/8` and IPv4 prefixes inside
  `10.0.0.0/8`.

## Impact

- `internal/provider/network.go`: prefix generation.
- `internal/provider/network_test.go`: regression coverage.
- `docs/provider.md`: operator-facing documentation.
- No API or wire-format change; provider state still carries prefix strings.
- No database migration: existing networks are left unchanged.
