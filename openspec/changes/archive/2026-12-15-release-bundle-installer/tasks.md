# Tasks

## 1. Installer and release bundle

- [x] 1.1 Replace the static units in `deploy/systemd/` with render templates (`friendsnet-provider.service.in`, `friendsnet-lighthouse.service.in`, `friendsnet-agent.service.in`, `friendsnet-nebula@.service.in`) and delete `deploy/systemd/system-wide/`; verify the templates contain placeholders for binary, data directory/instance, and Nebula path and that no system-wide unit files remain.
- [x] 1.2 Rewrite `deploy/install.sh` as a standalone component installer: positional component selection, TTY multi-select, non-TTY no-args error, `fn` sudo-only handoff, root-rejects-`fnd`/`fnl`, user-unit rendering/enable/linger, collision refusal, Nebula path detection, and no unit start; verify with a temporary-HOME/PREFIX test script using stubbed `systemctl`/`loginctl` covering each path.
- [x] 1.3 Update `Makefile`'s `dist` target to copy `deploy/install.sh` and the installer templates into each `friendsnet-linux-<arch>` directory and tarball; verify `make dist` produces the expected bundle contents and the extracted installer resolves its assets without the repo.
- [x] 1.4 Update `packaging/nfpm.yaml` to remove the deleted system-wide unit entries and reflect that units are installed by the bundle installer; verify every referenced source path exists.
- [x] 1.5 Update installation sections in `docs/units/fnd/setup.md`, `docs/units/fnl/setup.md`, and `docs/units/fn/setup.md` for bundle extraction, component selection, unit installation/enablement, start-after-init flow, Nebula warning, and removal of `SYSTEM_WIDE`; verify documented commands match the installer flags and no stale `SYSTEM_WIDE` instructions remain.

## 2. Provider initialization and user-service removal

- [x] 2.1 Remove `--service`/`--no-service`, the service prompt, unit collision, and systemd calls from `cmd/fnd/main.go`; delete `internal/userservice` (and its tests); update `cmd/fnd/main_test.go`; verify `go test ./cmd/fnd ./internal/...` passes and `--no-service` is rejected as an unknown flag.
- [x] 2.2 Update `docs/units/fnd/setup.md`, `docs/units/fnd/calls/cli.md`, and `docs/units/fnd/README.md` for the provider flow without systemd management; verify `go test ./docs` passes and no docs reference `fnd init --service`/`--no-service`.

## 3. Lighthouse config and first-run state

- [x] 3.1 Refactor `internal/lighthouse` initialization so `fnl serve` can load `config.json`, return an actionable path/minimal-example error when missing or invalid, and atomically create only missing `state.json` (identity, Nebula keypair, self-signed TLS cert) without a claim code; verify unit tests cover missing config, invalid config, first-run initialize, repeat reuse, and no state creation outside serve.
- [x] 3.2 Remove the `fnl init` subcommand and its prompt/flag/helper code from `cmd/fnl/main.go`, wire serve-only auto-initialization, make other local commands report not-initialized without writing state, and preserve `--dir` > `FNL_DIR` > XDG precedence; verify `go test ./cmd/fnl` covers removal, first serve, status-before-serve, and directory precedence.
- [x] 3.3 Update `docs/units/fnl/setup.md`, `docs/units/fnl/calls/cli.md`, `docs/units/fnl/state.md`, `docs/units/fnl/README.md`, and `docs/units/fnl/calls/claim.md` for hand-written `config.json` and serve-only state initialization; verify `go test ./docs` passes and no `fnl init` references remain in `docs/`.

## 4. Container entrypoint

- [x] 4.1 Update `deploy/docker/fnl-entrypoint.sh` to render `config.json` from `FNL_*` variables only when missing, preserve existing configs, refuse empty config when `FNL_AUTO_INIT=0` with config instructions, and exec `fnl serve`; update `deploy/compose/lighthouse.env.example` comments; verify shell syntax and the image smoke-test expectations cover empty volume, existing config without state, restart, missing host, and auto-init refusal.
- [x] 4.2 Update `docs/units/fnl/deploy-docker.md` for config rendering and the new `FNL_AUTO_INIT` meaning; verify `go test ./docs` passes and the documented explicit-config flow no longer invokes `fnl init`.

## 5. Scripts, cross-repo documentation, and version

- [x] 5.1 Update `scripts/smoke.sh`, `scripts/docker-e2e.sh`, `scripts/docker-e2e-nebula.sh`, and `scripts/smoke-lighthouse-image.sh` to write `config.json` instead of calling `fnl init`, drop `--no-service`, and remove explicit-init expectations; verify `scripts/smoke.sh` completes and updated shell scripts pass `sh -n`/`bash -n`.
- [x] 5.2 Update `docs/user/getting-started.md`, `docs/shared/project/release-checklist.md`, `docs/units/fn/setup.md` service-start commands, and `AGENTS.md` for installer-owned units, serve-only lighthouse init, removed system-wide path, and new test expectations; verify `go test ./docs` and `grep` show no stale `fnl init`, `--no-service`, or `SYSTEM_WIDE` references outside OpenSpec archives/changes.
- [x] 5.3 Update the root `VERSION` file to `2.0.0` for the breaking CLI and installation contract changes; verify the version format test and `make build` stamping pass.

## 6. Integration verification

- [x] 6.1 Run `go test ./... -count=1`, `go vet ./...`, and `make build`; verify all pass.
- [x] 6.2 Run `make dist` and inspect/extract the generated bundle; verify tarball checksums and that the installer script plus unit templates are present for both architectures.
- [x] 6.3 Run `scripts/smoke.sh` and, when Docker is available, the affected image/e2e checks; verify the lighthouse initializes from hand-written config and no command touches the host systemd user configuration.

## Workflow follow-up

- Archive the change after implementation and verification are complete.
- Verify the archived `local-deployment`, `lighthouse-container`, and `release-versioning` specs.
