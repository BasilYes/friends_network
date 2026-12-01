# Tasks — 000003 Host policy

Ordered. Every task names the criterion it satisfies.

## Data

- [ ] R-003 add the `policy_rules` migration: `host_id`, `group`, `proto`, `port`, `created_at`, `created_by`, unique on `(host_id, group, proto, port)`
- [ ] R-001 seed the default ICMP row at first render, attributed to `system`, so the default is data rather than a code branch

## Renderer

- [ ] R-001 build the shared config renderer used by bootstrap and enrollment: deterministic output, generated-file header, firewall block derived from rows only
- [ ] R-002 render `outbound: allow all` and `inbound:` containing exactly the seeded ICMP rule when no policy rows exist; assert no implicit allow sneaks in
- [ ] R-007 validate a rule before any write: protocol in `{tcp,udp,icmp}`, port range, non-empty group, group present among signed certificate groups

## Apply path

- [ ] R-006 implement the three-step apply: render to `.new`, validate with `nebula -test -config`, atomic rename, `nebula ctl reload`
- [ ] R-006 implement rollback: on reload failure restore the previous config, reload again, exit non-zero with Nebula's message verbatim
- [ ] R-003 implement `fnet policy allow --group <g> --tcp|--udp|--icmp [port]` end to end, including the audit row and reload
- [ ] R-004 implement `fnet policy deny` with no-op semantics when the row is absent, and a warning when the ICMP row is removed
- [ ] R-005 assert the command path never accepts a peer or host identifier; add a test that the CLI rejects unknown positional arguments

## Visibility

- [ ] R-009 implement `fnet policy list`: rules with age and origin, plus a drift line comparing rows to the running config
- [ ] R-008 write one `policy` audit row per change with timestamp, group, proto, port, action, resulting rule count
- [ ] R-002 add the acceptance test: two hosts, ping works, `nc` to any port refused, then one `allow` and the port answers without restarting Nebula
- [ ] R-008 add the reverse test: `deny` closes the port, and removing the ICMP row produces the `status` warning
