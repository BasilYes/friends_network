# Proposal

## Why

After the installer starts `friendsnet-agent.service`, joined networks disappear
because the daemon keeps `config.json` in memory from startup and rewrites the
whole file every reconcilation pass, overwriting memberships written by a
concurrent `fn join`, `fn leave`, or `fn expose` process. Reinstalling or
updating the agent surfaces this as lost joined networks.

## What Changes

- Serialize all production `<agent-dir>/config.json` writes with an advisory
  lock and a reload-modify-save helper in `agentconfig`, including first-open
  load-or-create.
- Serialize `expose.yaml` writes with an advisory lock and reload-modify-save
  helper so concurrent `fn expose add/rm` commands preserve each other's entries.
- Make the daemon reconciliation pass reload the current on-disk configuration
  and persist only its own membership observations by merging into the freshest
  config under the lock, never resurrecting removed memberships or regressing a
  newer revision.
- Make `fn join`, `fn leave`, and `fn expose add/rm` persist their config
  changes through the same locked reload/merge path so concurrent CLI and daemon
  activity preserves each other's changes. Reject duplicate TUN names and make
  `fn join` allocate and re-apply against fresh on-disk config under the lock.
- Document the lock files and concurrent-update behavior, add regression tests,
  and bump `VERSION` with a patch increment (fix).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-reconciliation`: Add a requirement that concurrent local configuration
  updates (daemon reconciliation vs. CLI membership changes) are preserved and
  that reconciliation reloads and merges observations without clobbering
  memberships, provider records, or newer revisions.

## Impact

- `internal/agentconfig` (config locking, locked load-or-create/update helpers,
  duplicate TUN validation)
- `internal/agent` (sync reload/merge persistence, join/leave/expose persistence,
  exposed-file locking, TUN allocation/retry)
- `cmd/fn` (CLI config and exposure writes via the locked paths)
- `docs/units/fn/state.md`, `docs/processes/reconciliation.md`,
  `docs/units/fn/calls/cli.md`
- Regression tests in `internal/agentconfig`, `internal/agent`, and `cmd/fn`
- `VERSION` (patch bump)
