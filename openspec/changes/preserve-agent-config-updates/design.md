# Design

## Context

See `proposal.md` — Why. The existing constraints that shape the approach:

- `<agent-dir>/config.json` is the single device-local source of truth for
  providers, memberships, guardrails, and each membership's last known state.
  `agentconfig.Save` already writes it atomically via temp file + rename.
- `agent.Open` loads the config once. `Agent.Sync` iterates that in-memory
  snapshot and unconditionally calls `a.Save()` at the end of every pass, even
  when nothing changed.
- CLI mutators (`Join`, `Leave`, `expose add/rm`) open their own agent instance,
  mutate their snapshot, and save the whole file when done.
- The installer now starts `friendsnet-agent.service` immediately, so the daemon
  and operator CLI naturally run concurrently.
- Tests and harnesses seed state with `a.Save()` and call `a.Sync` without a
  separate process boundary; the agent targets Linux with systemd.

## Goals / Non-Goals

**Goals:**

- No concurrent daemon/CLI configuration write may drop memberships, provider
  records, or newer applied revisions.
- The daemon sees CLI changes on its next pass instead of preserving a stale
  startup snapshot.
- Keep the `config.json` schema and wire contracts unchanged; add no dependency.

**Non-Goals:**

- No single-writer daemon socket or daemonization of CLI commands.
- No cross-process locking of membership directories, rendered files, or
  Nebula reload/apply operations.
- No change to provider/lighthouse config handling or provider-controlled state.
- No fix for the CLI default directory mismatch (`./data/fn` vs.
  `/var/lib/friendsnet/agent`), which is a separate issue.

## Decisions

- **Advisory `flock` on `<agent-dir>/config.lock` via `agentconfig.Update`.**
  Add a helper that opens/creates the lock file (`0600`), takes `LOCK_EX`,
  loads or creates the config, runs a mutation callback, saves atomically, and
  returns the saved config. Readers stay lock-free because writes are atomic
  renames. Rejected alternatives: trusting atomic rename alone (prevents
  corruption but not lost updates), `O_EXCL` lock files (stale locks after a
  crash), or a database (unnecessary for one JSON document).
- **Daemon pass: fresh snapshot read, locked merge write.** `Agent.Sync` reloads
  the config from disk at pass start so memberships, providers, and guardrails
  added by CLI are used in that pass. It operates on the snapshot while doing
  network/apply work, collects each processed membership's runtime observations
  (revision, certificate fields, groups, overlay IPs, host identity, last known
  state, transfer endpoint, instance state, last handshake) plus any provider
  endpoint refresh, and persists them in one locked reload-modify-save at the
  end. The merge only touches memberships still present in the fresh config,
  and only copies revision-bound identity fields when the observed revision is
  at least the stored revision, so an in-flight pass cannot resurrect a removed
  membership or regress a newer apply. Provider endpoint updates apply only if
  the provider record still exists.
- **CLI mutations persist through the same locked helper.**
  `Join` upserts its provider and membership into a freshly loaded config after
  a successful apply (and reports a duplicate if that membership appeared
  concurrently). `Leave` removes its membership/provider from a freshly loaded
  config after disabling and deleting the membership directory. `expose add/rm`
  merges the updated membership observations by key into a freshly loaded config.
  `Agent.Save` remains as a snapshot writer for test seeding, but production
  paths stop calling it.
- **Surface persistence errors instead of ignoring them.** A pass-start reload
  failure or final locked merge failure is reported as a sync error result
  rather than silently discarded; on-disk config remains whatever the last
  atomic write produced.
- **Tests must cross the real process boundary.** Existing tests that seed
  `a.Cfg` in memory and immediately call `a.Sync` are updated to save first.
  New regression tests cover stale-daemon preservation, concurrent join/leave,
  leave during an in-flight pass, revision monotonicity, and the lock helper.
- **Patch version bump.** This is a behavioral fix with no new capability:
  `VERSION` moves `2.1.0` -> `2.1.1`.

## Risks / Trade-offs

- [Config is protected but a concurrent CLI apply and daemon apply could still
  race on membership files or systemd units] -> Both check the applied revision
  and render the same or newer state; config merging prevents the reported
  membership loss. Full apply serialization stays out of scope.
- [Advisory locks only coordinate cooperating agent processes] -> All writers
  are `fn` commands and the daemon; manual edits are already unsupported while
  the service runs.
- [Reloading at pass start means embedded/test callers must persist before
  calling `Sync`] -> Tests are updated; real daemon and CLI already operate
  through disk.
- [Lock file persistence] -> `config.lock` is a harmless empty file; it is
  documented in the state layout and ignored by loading.

## Migration Plan

No data migration: `config.json` keeps its schema and existing installs load
unchanged. The lock file is created lazily on the next write. Upgrade by
replacing the binary and restarting `friendsnet-agent`; rollback restores the
previous binary, which ignores `config.lock` and still reads the same config
(though the old race returns).
