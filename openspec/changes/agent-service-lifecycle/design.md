# Design

## Context

See `proposal.md` for motivation. Two existing pieces of the agent shape the
approach:

- Service operations are device-local guardrails in `<agent-dir>/config.json`
  (`reload_command`, `restart_command`, `status_command`). They are formatted
  with the membership's `Service` value, executed through `/bin/sh -c` in
  production, and replaced by `Agent.RunCommand`/`RunStatus` hooks in tests.
- `Apply` already stages and validates files, atomically swaps them, then
  reloads/restarts and checks health, rolling back to a directory snapshot on
  failure. `Leave` removes the membership directory and entry, but production
  currently never stops the unit (only a test hook issues `systemctl stop`).

The privileged `fn` system unit is installed by the root phase of
`deploy/install.sh`; provider and lighthouse user units use a different helper
and must keep the enable-without-start contract.

## Goals / Non-Goals

**Goals:**

- The agent is enabled and running immediately after `install.sh fn`.
- Joining a network leaves its Nebula unit enabled and running with no extra
  systemd commands; leaving disables and stops it.
- Service lifecycle commands stay configurable so non-systemd harnesses (smoke
  tests, Docker e2e) can stub them.

**Non-Goals:**

- No change to provider/lighthouse user unit behavior (still enabled, not
  started).
- No daemon reload orchestration beyond the existing installer
  `daemon-reload`.
- No automatic cleanup of provider trust-anchor records on leave beyond the
  current behavior.

## Decisions

- **Add `enable_command` / `disable_command` guardrails** rather than
  hard-coding `systemctl` in `Apply`/`Leave`. Defaults are
  `systemctl enable --now %s` and `systemctl disable --now %s`, matching the
  existing `%s` service formatting. This preserves the device-local command
  abstraction and lets tests and e2e scripts set `true %s` or equivalent.
- **Use one command runner for enable/disable/reload/status.** Factor the
  existing `/bin/sh -c` execution and `RunCommand` hook into a helper so leave
  uses the real command path in production instead of the current test-only
  `RunCommand` check.
- **Run enable on every successful apply, after config files are final and
  before reload/restart.** `systemctl enable --now` is idempotent; running it
  each time ensures a manually disabled unit is re-enabled on the next
  reconciliation and removes the need for a persisted "enabled" flag. On
  enable failure, restore the directory snapshot, attempt the same rollback
  reload as a reload failure, and leave the membership revision unchanged.
- **Run disable before removing membership files on leave.** If the disable
  command fails, return the error without deleting files or the config entry so
  the operator can retry; this avoids leaving an enabled unit pointed at a
  deleted config.
- **Change only `run_system_manager` to `enable --now`** in the installer.
  `run_user_manager` remains `enable` only. Update installer messages and the
  `fnd init` next-step text to drop the manual start/enable instructions.
- **Place enable failure after config validation.** Validation and config-test
  failures still happen before any service state changes, preserving existing
  rollback behavior.

## Risks / Trade-offs

- [Running the agent from install starts `fn daemon` before any membership
  exists] -> `fn daemon` already creates an empty config and loops harmlessly
  with no memberships; `StateDirectory` creates the data directory.
- [Enable command fails on systems without systemd] -> Defaults match the
  existing reload/restart commands, which already require systemd; tests and
  container harnesses can override the guardrails.
- [Every apply invokes `systemctl enable --now`] -> Idempotent and cheap; avoids
  tracking a new persisted field and keeps the unit enabled invariant explicit.
- [Leave fails if the unit is already absent or systemd is unavailable] ->
  Preserves state for retry and surfaces an actionable error instead of
  silently leaving an enabled unit with no config.

## Migration Plan

Existing installs keep their `config.json`; missing `enable_command` and
`disable_command` receive defaults on load. On upgrade, re-running the installer
enables/starts the agent (a manual restart is still needed if the running agent
binary was replaced), and the next successful apply enables any existing
membership unit. Rollback simply reverts the binaries/units; explicit operator
`systemctl enable --now` commands continue to work.
