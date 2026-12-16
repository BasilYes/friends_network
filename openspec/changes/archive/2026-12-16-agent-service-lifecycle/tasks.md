# Tasks

## 1. Guardrail commands for membership service lifecycle

- [x] 1.1 Add `enable_command` and `disable_command` to `agentconfig.Guardrails` with defaults `systemctl enable --now %s` and `systemctl disable --now %s` in `ApplyDefaults`; verify `internal/agentconfig` tests cover the defaults on load and explicit overrides.
- [x] 1.2 Update guardrail examples and non-systemd fixtures (`docs/examples/agent-config.json`, `scripts/smoke.sh`, `scripts/docker-e2e.sh`, `scripts/docker-e2e-nebula.sh`) with stub enable/disable commands; verify `go test ./docs` and the fixture configs still parse.

## 2. Agent apply and leave lifecycle

- [x] 2.1 Factor the existing service command execution into a shared helper used by reload, status, enable, and disable so production executes the configured command with `/bin/sh -c` and tests/harnesses can use the command hook; verify `go test ./internal/agent` passes with existing reload/status tests.
- [x] 2.2 In `Agent.Apply`, run the configured enable command for the membership service after writing the final config and before reload/restart, rolling back the snapshot and leaving the revision unchanged if it fails; add tests covering the enable-before-restart order and enable failure rollback.
- [x] 2.3 In `Agent.Leave`, run the configured disable command before deleting the membership directory/state, returning the error and preserving the membership if the command fails; update the leave test to expect `systemctl disable --now <service>` and cover failure retention.
- [x] 2.4 Update agent docs (`docs/units/fn/setup.md`, `docs/user/join-a-device.md`, `docs/user/getting-started.md`) for automatic membership unit enable/start on join, automatic disable/stop on leave, and the new guardrail commands; verify `go test ./docs` passes.

## 3. Installer and provider init guidance

- [x] 3.1 Change the root `fn` phase in `deploy/install.sh` to run `systemctl enable --now friendsnet-agent.service`, update its success/manual messages, and keep `run_user_manager` enable-without-start for `fnd`/`fnl`; verify `scripts/test-installer.sh` asserts `enable --now` for the agent and still rejects starting user units.
- [x] 3.2 Remove the manual agent start step from `fnd init` next steps (`cmd/fnd/main.go`) and update `cmd/fnd/main_test.go`, `docs/units/fnd/setup.md`, `docs/units/fn/setup.md` (install/upgrade wording), `docs/shared/project/release-checklist.md`, and the related `AGENTS.md` installer invariant; verify `go test ./cmd/fnd` and `go test ./docs`.

## 4. Version and integration verification

- [x] 4.1 Bump `VERSION` from `2.0.0` to `2.1.0` for the new lifecycle behavior; verify the version-format test passes.
- [x] 4.2 Run `make test`, `go vet ./...`, and `scripts/test-installer.sh`; confirm all pass and the working tree contains no generated `dist/` changes.

## Workflow follow-up

- Archive the change after implementation and verification are complete.
