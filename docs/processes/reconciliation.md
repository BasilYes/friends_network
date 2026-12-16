# Reconciliation

Calls: units/fn/calls/cli.md

Reconciliation is the agent's local apply loop. It fetches one cached entry,
proves it, decrypts it, checks it against local reality, renders and tests a new
Nebula configuration, swaps files atomically, reloads the instance, and records
the revision. Beyond the state fetch it makes no remote calls.

## Loop

```mermaid
sequenceDiagram
    autonumber
    participant A as Agent (fn)
    participant L as Transfer endpoint
    A->>L: HostAuth purpose=state (try endpoints in order)
    L-->>A: HostEntry
    A->>A: Verify provider signature and every binding, decrypt, strict decode
    A->>A: Detect prefix conflicts with other memberships and local routes
    A->>A: Validate exposure against the state's catalog and host list
    A->>A: Render config, run nebula -test
    A->>A: Snapshot and atomically swap files
    A->>A: Reload or restart the instance, health-check it
    A->>A: Record revision, certificate, groups, addresses, last known state
```

A failure at any validation or health step restores the previous files and, when
the instance was already changed, reloads the last known good configuration. The
recorded revision does not advance, so the next pass retries.

## Rules

- Only a strictly newer revision is applied.
- A conflict with another membership's prefixes or a local route is refused
  before rendering; the provider never sees the conflict except through the
  enrollment-time hints.
- Exposure is validated against the state being applied, not the previous one.
- A restart is used on the first apply and when overlay addresses change; an
  ordinary renewal reloads.
- The agent never requests renewal and never contacts the provider.

## Configuration and concurrent updates

`Agent.Open` loads or creates `config.json` under the same config lock, so a
concurrent first open cannot overwrite a CLI or daemon update. Every pass
reloads `config.json` from disk at start, so memberships, providers, and
guardrails added by a CLI command are used immediately. The daemon does not save
that startup snapshot: at the end of the pass it takes the config lock and
merges its observations into the freshest on-disk config instead.

- Membership revision-bound fields (revision, certificate fingerprint and
  expiry, groups, overlay IPs, host identity, and last known state) are copied
  only when the observed revision is at least the stored revision.
- Non-revision observations (transfer endpoint, instance state, last handshake)
  are updated for memberships still present.
- A membership removed during the pass is never recreated, and a provider
  endpoint refresh applies only while the provider record still exists.
- A reload or merge failure is reported in the sync result; the on-disk file
  remains whatever the last atomic write produced.

## Offline behavior

When every endpoint is unreachable, the instance keeps its last configuration and
the loop backs off (the daemon doubles the wait up to 15 minutes). No local state
is deleted and the certificate stays in use until it expires.

## Observable result

`fn status` reports the revision, certificate expiry, instance state, endpoint in
use, and effective exposure. Only the lighthouse-observed fetch time and applied
revision reach the provider; detailed health stays on the device.

The CLI surface is [../units/fn/calls/cli.md](../units/fn/calls/cli.md), and the
files touched are described in [../units/fn/state.md](../units/fn/state.md).
