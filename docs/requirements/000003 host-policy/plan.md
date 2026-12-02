# Plan — 000003 Host policy

Depends on criteria: R-001 … R-009

## Affected system parts

- `spec/units/0001 friends-network/database/` — new table `policy_rules`
- `spec/units/0001 friends-network/service/` — new `policy` command group, shared config renderer, reload path
- `spec/processes/enrollment/` — its generated config now comes from this renderer rather than a fixed template

## Approach

**Rules are rows, the config is a rendering.** `policy_rules` holds one row per allow rule: `host_id`, `group`, `proto`, `port`, `created_at`, `created_by`. Unique on `(host_id, group, proto, port)`, so "allow twice" is one row, not two. The Nebula firewall block is *derived* from these rows on every render; nothing hand-edits a generated config, and a config without a matching row is treated as drift and rewritten.

**The default is a seeded rule, not a special case in code.** On first render the host gets one row: `group: <network members>`, `proto: icmp`, `port: any`. Everything else is absent. That keeps one code path — "render whatever rows exist" — instead of a hardcoded default that later rules have to work around.

**Three-step apply, with rollback:**
1. Render to `config.yaml.new`.
2. Validate with `nebula -test -config config.yaml.new` — Nebula's own parser, non-zero exit on a faulty config. We never reason about validity ourselves.
3. If valid, rename over `config.yaml` and issue `nebula ctl reload -config <path>`. If the reload reports failure, restore the previous file and reload again; the command exits non-zero with Nebula's own message.

That sequence is what makes `R-006` true: an invalid rule set can never become the live config, and a failed reload never leaves the host serving a config that differs from disk.

**Validation happens before any write** (`R-007`): protocol in `{tcp, udp, icmp}`, port 1-65535 (or `any` for icmp), group non-empty and present among the groups actually signed into certificates in this network. A group nobody holds is almost always a typo, and rejecting it is cheaper than debugging a rule that silently matches nothing.

**`policy list` reads the rows and the running config**, and reports a mismatch explicitly rather than picking a winner. Drift detection here is the same code path `status` uses.

## Data and API changes

- Migration: `policy_rules` with the unique index and a `created_by` text column.
- CLI: `fnet policy allow|deny --group <g> --tcp|--udp|--icmp [port]`, `fnet policy list`.
- Control channel: `nebula ctl reload` on the local control socket; no new listener, no remote path.

## Risks

- **Reload is not a restart.** Existing flows survive a reload through conntrack, so a `deny` may appear not to work while an old connection is still up. Mitigation: the command says so when a rule is removed, and `policy list` reports the rule as gone even if a peer's existing connection lingers.
- **Removing the ICMP row makes the host look dead.** Mitigation: allowed, with a warning at removal and a `status` line that says reachability can no longer be verified — `R-009`.
- **Two sources of truth** (rows vs rendered config) drift when someone edits the YAML by hand. Mitigation: generated-header check at start, re-render on mismatch, and a log line naming the drift. Hand-edits are not respected, they are overwritten.
- **`nebula -test` is a static check**, it cannot prove the rule does what the operator meant (wrong group, wrong direction). Mitigation: the acceptance test connects for real in both directions.

## Rollout and rollback

Local to one host; opening a port is reversible with one command. The only irreversible act in this requirement is leaving a port open and forgetting, which is why `policy list` prints age and `status` repeats the open-port list on every run instead of only when it changes.

## Open decisions

- **Decided 2026-12-02:** ICMPv4 and ICMPv6 are admitted by the same seeded rule.
- `TBD(owner)` Whether a rule may name a source host instead of a group.
- `TBD(owner)` Port ranges: one row per port, or a range column.
