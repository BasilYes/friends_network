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
  returns the saved config. `LoadOrCreate` (used by `Agent.Open`) shares the
  same locked wrapper and an internal unlocked helper with `Update`, so a
  concurrent first open cannot overwrite an update. Plain reads stay lock-free
  because writes are atomic renames, while `Agent.Open` takes the lock to
  load-or-create. Rejected alternatives: trusting atomic
  rename alone (prevents corruption but not lost updates), `O_EXCL` lock files
  (stale locks after a crash), or a database (unnecessary for one JSON
  document). The exported `Config.Save` and `Agent.Save` helpers are documented
  unlocked snapshot writers for tests only and are not called by production
  paths.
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
- **`expose.yaml` uses the same locked reload-modify-save pattern.**
  `UpdateExposure` serializes writes on `<agent-dir>/expose.lock`, reloads the
  latest YAML document, mutates, validates as needed, and saves atomically.
  `AddExposure`, `RemoveExposure`, and the CLI `expose add/rm` paths use it so
  concurrent additions for different memberships both survive.
- **TUN names are unique and allocated against fresh config.**
  `agentconfig.Validate` rejects duplicate non-empty TUN names. `Join` reloads
  the config before applying and validates duplicates and prefix conflicts
  against the fresh config, then persists under the config lock. If another join
  claimed the chosen TUN in the meantime, the locked update returns a retry
  signal, and `Join` allocates the next free TUN from the fresh config and
  re-applies/re-renders before persisting, without failing after consuming the
  invite or sharing a TUN.
- **Surface persistence errors instead of ignoring them.** A pass-start reload
  failure or final locked merge failure is reported as a sync error result
  rather than silently discarded; on-disk config remains whatever the last
  atomic write produced.
- **Tests must cross the real process boundary.** Existing tests that seed
  `a.Cfg` in memory and immediately call `a.Sync` are updated to save first.
  New regression tests cover stale-daemon preservation, concurrent join/leave,
  leave during an in-flight pass, revision monotonicity, the lock helper,
  concurrent first-open against `Update`, concurrent `expose.yaml` additions,
  and concurrent joins allocating distinct TUNs.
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
- [Lock file persistence] -> `config.lock` and `expose.lock` are harmless empty
  files; both are documented in the state layout and ignored by loading.
- [Concurrent joins can re-apply before persisting] -> When a TUN collision is
  detected under the lock, the join renders and applies again with the next free
  TUN; this avoids failing after enrollment and keeps TUN allocation unique.

## Migration Plan

No data migration: `config.json` keeps its schema and existing installs load
unchanged. The lock files are created lazily on the first locked open or update:
`config.lock` is created by any `Agent.Open` (`LoadOrCreate` locks even when
only reading an existing config), and `expose.lock` is created by the first
exposure update. Upgrade by replacing the binary and restarting
`friendsnet-agent`; rollback restores the previous binary, which ignores both
`config.lock` and `expose.lock` and still reads the same config (though the old
race returns).
