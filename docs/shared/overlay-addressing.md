# Overlay addressing

Each network owns one IPv6 prefix and one IPv4 prefix. Hosts receive host
addresses inside those prefixes; the prefixes are also the network's
`AllowedCIDRs` and the CA's permitted prefixes.

## Network prefixes

A network gets both prefixes at creation, chosen randomly:

| Family | Prefix | Source of randomness |
| --- | --- | --- |
| IPv6 | a `/64` ULA inside `fd00::/8` | 56 random bits: 40-bit global ID plus 16-bit subnet |
| IPv4 | a `/24` inside `10.0.0.0/8` | the second and third octets; the fourth is the zero network address |

Allocation retries up to 32 times until both prefixes differ from every existing
network's prefix. If no unique pair is found, network creation fails. Prefixes
are not derived from names or IDs, and they cannot be chosen by hand through the
API. `NetworkPrefixes` parses the stored strings; `RandomPrefixes` generates a
pair.

## Host addresses

`AllocateAddresses` assigns the next free host number in each family:

- Host number 1 is reserved for a lighthouse in both families.
- Hosts start at number 2.
- The IPv6 address is the network's `/64` with the host number in the low 16
  bits, assigned as a `/128`.
- The IPv4 address is the network's `/24` with the host number in the last
  octet, assigned as a `/32`.
- IPv4 allocation stops after number 254. IPv6 exhaustion is reported as an
  error.

The first lighthouse in a network receives `.1` in both families. Later
lighthouses receive the next free host number. A revoked host's address stays
reserved because the host row still holds it.

## Dual-stack and IPv4 conflicts

A new host normally receives both an IPv4 and an IPv6 address. It receives
**IPv6 only** when the agent reports an IPv4 conflict:

- one of the agent's existing membership prefixes overlaps this network's IPv4
  prefix, or
- one of the agent's local routes overlaps it, or
- another provider's host address known to the agent overlaps it.

The conflict test is `p.Overlaps(networkPrefix)` in either direction. The agent
supplies `existing_prefixes` and `conflicting_routes` during enrollment; the
provider adds the addresses of hosts in its other networks. An IPv6-only
certificate is valid and the host can still reach every IPv6 peer.

## Rejection rules

- Two networks in one provider never share a prefix; creation retries and then
  fails rather than reuse one.
- A host address must fall inside a CA-permitted prefix. Certificate signing and
  the lighthouse provisioning check both enforce this.
- An agent rejects a state whose membership or lighthouse addresses fall outside
  the declared `allowed_cidrs`, and refuses to apply a membership whose prefixes
  overlap another local membership or a local route.
- Transfer endpoints and Nebula underlays are not overlay routes and are never
  tested for conflicts.
