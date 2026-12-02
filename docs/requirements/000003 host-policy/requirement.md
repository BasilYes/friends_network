# 000003 Host policy

Status: clarified
Owner: gateway-owner
Opened: 2026-12-01

## Intent

Deny-by-default is only usable if opening a port is a single, safe command. This requirement gives each host a policy: the list of inbound allow rules it will enforce, editable by the person who owns that machine, applied by regenerating its Nebula config, and visible in `status` so "nothing is open" is never mistaken for "the network is broken".

The default is deliberately minimal: ICMP works, so `ping` proves the tunnel; nothing else answers, so a compromised or careless peer cannot reach a single port you did not open.

## Users and scenarios

- **Host owner, day one** — enrols, pings a friend, and sees ICMP answered but every port closed. Understands immediately that the tunnel works and nothing is exposed.
- **Host owner, sharing something** — opens one port for one group with one command, and can see exactly what is now exposed and when it was opened.
- **Host owner, closing down** — removes a rule; the change applies without restarting the tube and without touching any other host.

## Acceptance criteria

- **R-001** GIVEN a freshly enrolled host WHEN its config is generated THEN the only inbound rule is ICMP from hosts in the same network, and `status` lists zero exposed TCP/UDP ports.
- **R-002** GIVEN a host with the default policy WHEN another member of the network pings it THEN ICMP is answered; WHEN that member connects to any TCP or UDP port THEN the connection is refused or dropped.
- **R-003** GIVEN the owner runs `fnet policy allow --group <group> --tcp <port>` WHEN the command succeeds THEN the rule is persisted with a timestamp, the host's config is regenerated, and the port answers after reload without a manual restart.
- **R-004** GIVEN an existing rule WHEN the owner removes it with `fnet policy deny` THEN the port stops answering and the removal is recorded; removing a rule that does not exist succeeds as a no-op and changes nothing.
- **R-005** GIVEN any policy command WHEN it is inspected THEN it can only act on the local host: no command accepts a peer identifier, and no remote API exists to change another machine's rules.
- **R-006** GIVEN a policy change WHEN the regenerated config fails to load THEN the previous config is restored, the host keeps serving under it, and the command exits non-zero naming the failure.
- **R-007** GIVEN a malformed rule WHEN it is submitted THEN it is rejected before any file is written — unknown protocol, port outside 1-65535, empty group, or a group that no certificate in this network uses.
- **R-008** GIVEN any policy change WHEN the audit log is inspected THEN there is one record with timestamp, group, protocol, port, action (`allow`/`deny`), and the resulting rule set size.
- **R-009** GIVEN the ICMP rule is removed WHEN `status` runs THEN it warns that reachability can no longer be verified by ping, without blocking the removal.

## Constraints

- Rules are per host and stored locally; there is no central policy server and no push mechanism.
- Only groups already present in signed certificates may be referenced — the policy matches groups, it does not create them.
- Every change is applied by regenerating the config and reloading Nebula; no in-place mutation of a running config file.

## Out of scope

- Pushing rules to other hosts, or any remote administration. **MVP scope, decided 2026-12-01:** the editor acts only on the host it runs on. Remote administration, if it ever exists, is its own requirement with its own trust model — never a flag added here.
- Time-based, user-based or application-aware rules.
- Port ranges, NAT, or forwarding beyond what Nebula itself offers.
- A UI; CLI only in MVP.

## Open questions

- **Decided 2026-12-01:** deny-by-default with ICMP allowed from hosts in the same network.
- **Decided 2026-12-02:** the seeded ICMP rule admits ICMPv4 and ICMPv6 together; one rule, both families.
- `TBD(owner)` Whether rules may specify a source host name, or only a group.
- `TBD(owner)` Whether `policy list` shows only local rules or also a reconciled view of what the running config actually enforces.
