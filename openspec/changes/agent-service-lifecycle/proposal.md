# Proposal

## Why

A freshly installed device still needs manual systemd steps before it works: the
installer enables `friendsnet-agent.service` but leaves it stopped, and after
`fn join` the operator must separately run `sudo systemctl enable --now
friendsnet-nebula@<provider>-<network>`. The agent already owns the
membership's Nebula instance, so it should manage that unit's enabled state
itself, and the installed agent should be running so periodic reconciliation
starts immediately.

## What Changes

- `deploy/install.sh` enables **and starts** `friendsnet-agent.service` in the
  root `fn` phase (still never starting user `fnd`/`fnl` units).
- `fn init` guidance and user/setup docs no longer tell operators to start the
  agent or enable each Nebula instance manually.
- The agent gains local guardrail commands for membership service lifecycle:
  `enable_command` (default `systemctl enable --now %s`) and `disable_command`
  (default `systemctl disable --now %s`).
- Applying a membership ensures its `friendsnet-nebula@<provider>-<network>`
  unit is enabled before the existing reload/restart; a failed enable fails the
  apply and restores the previous configuration.
- `fn leave` disables and stops the membership unit through the same command
  path before removing its directory and state, leaving other memberships
  untouched.
- Installer, agent, and CLI tests plus docs/specs are updated, and `VERSION`
  takes a minor bump for the new automatic lifecycle behavior.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `local-deployment`: The privileged agent install now enables and starts
  `friendsnet-agent.service`; provider-init guidance and unit docs no longer
  require a separate agent start.
- `agent-reconciliation`: Per-membership instance supervision now includes
  enabling the membership service unit on apply and disabling/stopping it on
  leave, using configurable local guardrail commands.

## Impact

- `deploy/install.sh`, `scripts/test-installer.sh`
- `internal/agentconfig` (guardrail defaults/validation)
- `internal/agent` (apply, leave, service command execution)
- `cmd/fnd` init next-step output and tests
- `cmd/fn` behavior is covered through `internal/agent`
- Docs under `docs/units/fn/`, `docs/units/fnd/`, `docs/user/`, and the release
  checklist
- `VERSION` (minor bump)
