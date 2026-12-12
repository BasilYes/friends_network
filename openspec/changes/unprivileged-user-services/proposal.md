# Proposal

## Why

The provider and lighthouse currently require a root-owned system user, `/var/lib/friendsnet` state, and hand-installed system units, even though neither binds a privileged port or needs elevated capabilities. The lighthouse additionally needs a second root Nebula unit and manual `nebula_*_command` configuration. This makes a personal provider or a small public lighthouse feel like a system daemon instead of a user-owned service.

## What Changes

- Default provider and lighthouse state to `$XDG_DATA_HOME/friendsnet/...` (normally `~/.local/share/friendsnet/...`). `FND_DIR`, `FNL_DIR`, and `--dir` continue to override.
- Make `fnd init` and `fnl init` interactive on a terminal: prompt for the provider/lighthouse identity, install a systemd **user** service, start it, and print the remaining setup commands.
- Keep non-interactive setup: explicit flags continue to work, with `--yes` and `--no-service` for scripts and tests.
- Run the lighthouse's Nebula instance as an unprivileged child (`tun.disabled: true`) under the user service instead of requiring `friendsnet-lighthouse-nebula@.service` and `nebula_*_command`.
- Keep the device agent privileged: `fn` still runs as a system service with TUN/network capabilities. Init output tells the operator the exact `fn join` and `systemctl enable --now friendsnet-agent` commands.
- **BREAKING**: the default provider/lighthouse directories move from `./data/*` and `/var/lib/friendsnet/*` to the XDG data directory. Existing deployments must pass the old `--dir` or move their state.
- **BREAKING**: the default install no longer creates a `friendsnet` system user or installs root provider/lighthouse units. System-wide deployments must opt in explicitly.
- Consolidate onboarding docs into four guides: `provider.md`, `agent.md`, `lighthouse.md`, and `lighthouse-docker.md`. Remove the overlapping `quickstart.md`, `enrollment-guide.md`, and `deployment.md`, folding their unique steps into the corresponding guide.

## Capabilities

### New Capabilities

- `local-deployment`: user-owned data directories, interactive initialization, systemd user service lifecycle, unprivileged lighthouse Nebula supervision, and the privileged agent boundary.

### Modified Capabilities

<!-- No existing capability requirements change. The provider and lighthouse
     behavior contracts stay the same; this change adds a deployment and
     installation contract around them. -->

## Impact

- CLI: `cmd/fnd/main.go`, `cmd/fnl/main.go`, `cmd/fn/main.go`.
- Shared deployment code: new package for XDG path resolution and systemd user unit rendering.
- Lighthouse: explicit Nebula supervision mode in `internal/lighthouse/config.go` and `internal/lighthouse/supervise.go`.
- Deployment assets: `deploy/install.sh`, `deploy/systemd/*`, `packaging/nfpm.yaml`.
- Docs: replace `quickstart.md`, `enrollment-guide.md`, and `deployment.md` with consolidated `provider.md`, `agent.md`, `lighthouse.md`, and `lighthouse-docker.md` content; update `README.md` and `AGENTS.md` links.
- Tests and scripts: `scripts/smoke.sh`, Docker e2e scripts, and CLI tests must use `--no-service`/`--yes` so they never touch a developer's real systemd user directory.
