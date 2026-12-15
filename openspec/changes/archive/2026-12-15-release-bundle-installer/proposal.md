# Proposal

## Why

Release tarballs contain binaries without the installer or systemd units they
need, while `fnd init` and `fnl init` each install systemd user services and the
standalone `deploy/install.sh` only works from a source checkout. Operators end
up with split installation paths and an installer that cannot be used from the
extracted release bundle.

## What Changes

- **BREAKING** `make dist` bundles `fnd`, `fn`, `fnl`, `install.sh`, and the
  systemd unit templates into each `friendsnet-linux-<arch>` directory and
  tarball. The extracted `install.sh` is self-contained.
- **BREAKING** `install.sh` selects components (`fn`, `fnd`, `fnl`) and installs
  everything each selected component requires:
  - Unprivileged `fnd`/`fnl` install as user services with absolute paths and
    per-instance lighthouse units; linger is enabled best-effort; units are
    enabled but not started.
  - The privileged `fn` phase requires root (re-invoked through `sudo` if
    selected by a non-root user), installs system units and the agent binary,
    and renders `friendsnet-nebula@.service` with the detected `nebula` path.
  - Root invocation allows only `fn`; selecting `fnd`/`fnl` as root fails.
  - Missing `nebula` produces a warning for `fn` and `fnl`.
- **BREAKING** `fnd init` and `fnl init` no longer install or manage systemd
  services: remove `--service`, `--no-service`, service prompts, and
  `internal/userservice`.
- **BREAKING** remove the `fnl init` subcommand entirely. `fnl serve` requires
  a hand-written `config.json` (failing with its path and a minimal example when
  missing) and auto-initializes `state.json` (identity, Nebula keypair,
  self-signed TLS certificate) on first serve only. `--dir` stays with
  precedence `--dir` > `FNL_DIR` > XDG default.
- **BREAKING** remove the legacy system-wide provider/lighthouse deployment:
  `SYSTEM_WIDE=1`, `deploy/systemd/system-wide/`, and related docs/packaging.
- Update the container entrypoint to render `config.json` from its environment
  when missing and then exec `fnl serve`; `FNL_AUTO_INIT=0` requires an existing
  `config.json`.
- Update docs, scripts, tests, and packaging for installer-owned units and the
  simplified lighthouse CLI.
- Semantic version bump: **major** (`1.0.2` → `2.0.0`), because CLI flags and
  the `fnl init` command are removed and server installation ownership changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `local-deployment`: systemd unit installation moves from `init` commands to
  the release installer; `fnl init` disappears and `fnl serve` auto-initializes
  state from a hand-written config; system-wide provider/lighthouse opt-in is
  removed.
- `lighthouse-container`: first-run initialization renders `config.json` from
  environment and delegates state creation to `fnl serve`; explicit-init refusal
  requires an existing config rather than an init command.
- `release-versioning`: binary release bundles include the standalone installer
  and systemd unit templates alongside the binaries.

## Impact

- Build/release: `Makefile` `dist` target, `deploy/install.sh`, `deploy/systemd/`,
  `packaging/nfpm.yaml`.
- CLI: `cmd/fnd/main.go`, `cmd/fnl/main.go`, removal of `internal/userservice`;
  updates to `cmd/fnd` and `cmd/fnl` tests.
- Lighthouse: `internal/lighthouse/init.go`/`open`/`serve` auto-initialization,
  container entrypoint `deploy/docker/fnl-entrypoint.sh`.
- Scripts/docs/tests: `scripts/smoke.sh`, Docker e2e scripts, image smoke test,
  `docs/units/{fnd,fnl,fn}/setup.md`, CLI/state docs, getting-started, release
  checklist, `AGENTS.md`, and all uses of `fnl init` / service flags.
