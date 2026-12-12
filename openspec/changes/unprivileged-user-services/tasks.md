# Tasks

## 1. Shared path and service rendering

- [x] 1.1 Add a shared XDG data-directory resolver for provider and lighthouse defaults, and verify table-driven tests cover `XDG_DATA_HOME` set/unset, missing `HOME`, and explicit overrides.
- [x] 1.2 Add a systemd user unit renderer and verify tests cover provider and lighthouse content, absolute binary/state paths, omitted `ProtectHome`/`StateDirectory`, sanitized instance names, and same-name/different-directory collisions.
- [x] 1.3 Add a user-service lifecycle helper for unit writing, `daemon-reload`, `enable --now`, and best-effort linger using an injectable command runner, and verify tests assert the commands plus the graceful "user manager unavailable" path.

## 2. Provider interactive initialization

- [x] 2.1 Switch `fnd`'s default directory to the XDG resolver and verify a unit test covers the fallback and `FND_DIR` precedence.
- [x] 2.2 Add prompt helpers and the `fnd init` interactive flow for name, directory, admin address, and generated-or-custom password, and verify injected-reader tests cover defaults, validation, and `--yes`.
- [x] 2.3 Wire `--service`/`--no-service`, user-unit installation, service start, existing-provider re-init, and next-step output into `fnd init`, and verify CLI tests assert that `--no-service` writes no unit and an existing provider keeps its identity.
- [x] 2.4 Update the `fnd` usage text and `docs/provider.md` for the interactive/user-service flow, and verify the documented init, service, and next-step commands match the CLI.

## 3. Lighthouse interactive initialization and Nebula ownership

- [x] 3.1 Switch `fnl`'s default directory to the XDG resolver and verify a unit test covers the fallback and `FNL_DIR` precedence.
- [x] 3.2 Add `nebula_mode` (`auto`, `child`, `systemd`) plus a `--nebula-mode` override with the documented precedence over `nebula_*_command` and systemd detection, and verify supervision tests cover every mode.
- [x] 3.3 Wire the interactive `fnl init` wizard, user-service installation with `--nebula-mode child`, and sub-1024 port rejection for unprivileged installs, and verify tests cover prompts, `--no-service`, and port validation.
- [x] 3.4 Update `docs/lighthouse.md` for the user-service flow, child Nebula ownership, ports/firewall, and verify the documented commands match the CLI.

## 4. Deployment assets and system-wide opt-in

- [x] 4.1 Rework `deploy/install.sh` so the default install writes binaries and agent system units only, with `SYSTEM_WIDE=1` opting into the legacy user/directories/units, and verify a temporary `PREFIX`/`UNITDIR` run creates no provider/lighthouse system files by default.
- [x] 4.2 Move the provider/lighthouse system units into `deploy/systemd/system-wide/`, update `packaging/nfpm.yaml` references, and verify shell syntax and packaging file references resolve.
- [x] 4.3 Update `AGENTS.md` deployment notes for XDG paths, user services, and the privileged agent boundary, and verify links and commands are current.

## 5. Documentation consolidation

- [x] 5.1 Fold the unique quickstart device steps into `docs/agent.md` and verify the guide covers install, join, expose, service enablement, status, and leave without relying on the removed quickstart.
- [x] 5.2 Fold the enrollment and deployment content into `docs/provider.md`, `docs/lighthouse.md`, and `docs/lighthouse-docker.md`, and verify each guide covers its component from install through first successful use.
- [x] 5.3 Remove `docs/quickstart.md`, `docs/enrollment-guide.md`, and `docs/deployment.md`, update `README.md` and every cross-link, and verify `grep` finds no references to the removed files and `go test ./docs` still passes.
- [x] 5.4 Update `docs/release-checklist.md` and known limitations for the new default install, and verify the checklist names the user-service smoke path and the system-wide opt-in.

## 6. Automation safety and unit coverage

- [x] 6.1 Update `scripts/smoke.sh` and the Docker e2e scripts to pass `--yes --no-service`, and verify a smoke run leaves `$HOME/.config/systemd/user` untouched.
- [x] 6.2 Add CLI tests proving non-terminal init never prompts and `--no-service` performs no service commands, and verify `go test ./cmd/fnd ./cmd/fnl` passes.
- [x] 6.3 Run `make test`, `make vet`, and `make build`, and verify all three complete without failures.

## 7. Integration verification

- [x] 7.1 Render provider and lighthouse user units in a test and verify them with `systemd-analyze --user verify` when the tool is available.
- [x] 7.2 Run `scripts/smoke.sh` and `make test-e2e-docker`, and verify both complete without touching the host systemd configuration.
- [ ] 7.3 Perform a manual first-run check on a real user session: `fnd init` and `fnl init` install, start, and survive a logout/login with linger enabled; record the observed commands and service states.
      WAIVED (2026-12-12): no real interactive login session is available in the
      development environment, so the logout/login survival check cannot be
      performed there. Deliberately left open; it remains a pre-release gate in
      `docs/release-checklist.md`. Everything automatable around it has been
      verified: rendered units pass `systemd-analyze --user verify`, linger is
      already enabled on the target machine, and `scripts/smoke.sh` plus
      `make test-lighthouse-image` pass without touching host systemd.

## Workflow follow-up

- Archive the change after the implementation and verification tasks are complete.
- Verify the archived `local-deployment` spec and update any remaining doc references.
