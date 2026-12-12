# Design

## Context

See `proposal.md` — Why. The current provider and lighthouse units assume a root-owned `friendsnet` system user and `/var/lib/friendsnet` state. The provider only binds loopback and connects outbound; the lighthouse binds public ports above 1024 and renders Nebula with `tun: disabled: true`. The device agent is the only component that genuinely needs TUN and network capabilities.

The relevant implementation points are:

- `cmd/fnd/main.go` and `cmd/fnl/main.go` currently only parse flags and call `provider.Init` / `lighthouse.Init`.
- `internal/lighthouse/supervise.go` selects between configured commands, a systemd-owned deployment, and a child process. A running systemd init currently wins over child supervision.
- `deploy/systemd/*` and `deploy/install.sh` implement the root-owned shape.
- `docs/` has overlapping onboarding paths: `quickstart.md`, `enrollment-guide.md`, and `deployment.md`.

## Goals / Non-Goals

**Goals:**

- Make the provider and lighthouse installable and runnable by an ordinary user with one command.
- Keep existing flag-driven and `--dir` behavior working for scripts.
- Make the lighthouse own its unprivileged Nebula child without a second unit.
- Leave the privileged agent path explicit and unchanged.
- Reduce onboarding documentation to four component guides.

**Non-Goals:**

- Making the device agent rootless or capability-free.
- Changing provider/lighthouse wire protocols or provider state fields.
- Automatic firewall changes; opening public ports still needs host privileges.
- Supporting non-systemd service managers in this change. Non-systemd hosts can still run `fnd serve` / `fnl serve` manually.

## Decisions

### D1. XDG data directories with explicit overrides

Add a small shared package (for example `internal/localpath`) that resolves:

- provider: `$XDG_DATA_HOME/friendsnet/provider`, fallback `~/.local/share/friendsnet/provider`
- lighthouse: `$XDG_DATA_HOME/friendsnet/lighthouse`, fallback `~/.local/share/friendsnet/lighthouse`

`FND_DIR`, `FNL_DIR`, and `--dir` retain precedence. The lighthouse stays one instance per directory; multiple instances use explicit `--dir` values, matching the current model. Using a name-derived subdirectory by default would make `fnl serve` ambiguous when no `--dir` is given.

The agent keeps its current default and system-service path. Init output spells out the agent directory explicitly so the printed commands match the unit.

**Alternative considered:** `~/.friendsnet` or `~/friendsnet`. Rejected because XDG is the standard unprivileged application-data location and respects `XDG_DATA_HOME`.

### D2. Interactive flow with explicit non-interactive switches

Interactive mode is selected only when standard input and output are terminals and `--yes` is absent. Non-terminal runs use flags and defaults and never read input.

- `--yes` suppresses prompts even on a terminal.
- `--service` forces user-unit installation.
- `--no-service` forbids unit installation.
- The pair is mutually exclusive.
- Default service behavior: install when interactive and systemd is available; do not install for `--yes`/non-terminal runs unless `--service` is passed.

This keeps `scripts/smoke.sh` and Docker e2e runs safe: they add `--yes --no-service` rather than accidentally writing to the developer's `~/.config/systemd/user`.

Provider prompts: name, directory, admin address, password handling. The password defaults to generated; if the operator chooses to set one, read it without echo using `golang.org/x/term`. Lighthouse prompts: instance name, public host, claim port, transfer range, UDP port, service installation.

`fnd init` does not create a network or claim a lighthouse. It prints the next-step commands after the service starts.

**Alternative considered:** treat any explicit flag as non-interactive. Rejected because it makes `fnd init --dir ...` silently skip prompts the operator still expects on a terminal.

### D3. Generated user units, minimal and home-compatible

Add a unit renderer that writes to `$XDG_CONFIG_HOME/systemd/user`, fallback `~/.config/systemd/user`:

- provider: `friendsnet-provider.service`
- lighthouse: `friendsnet-lighthouse-<instance>.service`

`<instance>` is sanitized from the lighthouse name. If a unit with the same name already points at a different directory, initialization refuses and asks for another name.

The unit uses absolute paths from `os.Executable()` and the resolved data directory:

```ini
[Unit]
Description=friendsnet provider (fnd)

[Service]
Type=simple
ExecStart=/abs/path/fnd serve --dir /abs/data/dir
Restart=on-failure
RestartSec=3
UMask=0077
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=default.target
```

The lighthouse unit adds `--nebula-mode child`. The renderer deliberately omits `StateDirectory=`, `ProtectHome=`, `ProtectSystem=`, `ReadWritePaths=`, and network targets: the state lives in the home directory, and the user manager's network target semantics differ from the system manager's.

Installation sequence:

1. Write the unit atomically.
2. Run `systemctl --user daemon-reload`.
3. Run `systemctl --user enable --now <unit>`.
4. Best-effort `loginctl enable-linger <user>`.

If `systemctl --user` is unavailable, keep the unit file, print the manual commands, and still report a successful identity initialization. If linger fails, print the exact `loginctl` command needed for boot start.

Re-running `fnd init` on an existing provider skips identity generation and offers to refresh/install the service. It cannot reprint the admin password or TOTP secret because they are not stored in plaintext.

**Alternative considered:** ship a systemd user template unit in `deploy/systemd/user/`. Rejected as the default because `ExecStart` needs the binary path and data directory, which only the initializing process knows. A generated unit avoids a second installation step and works from a `make build` binary in any location.

### D4. Explicit lighthouse Nebula supervision mode

Add `nebula_mode` to the lighthouse config with values `auto`, `child`, and `systemd`. Resolution order becomes:

1. `--nebula-mode` flag
2. `nebula_mode` config value
3. existing `auto` behavior: commands, then systemd, then child

`fnl init` writes `nebula_mode: child` when it installs a user service, and the generated unit also passes `--nebula-mode child`. That makes the user-service path independent of host-wide systemd detection, while container installs keep working through `auto`. A system-wide deployment can set `systemd` or configure `nebula_*_command` as before.

The child already runs `nebula -config .../nebula/config.yml`, and provisioning already writes `tun: disabled: true`. No capability or TUN changes are needed.

Unprivileged installs reject or clearly warn about claim, transfer, or UDP ports below 1024, since binding them would require privileges.

**Alternative considered:** infer child mode from running as a non-root user. Rejected because it is implicit, breaks when capabilities or user namespaces change, and makes tests environment-dependent.

### D5. Default install is user-owned; system-wide is opt-in

`deploy/install.sh` installs the three binaries and the agent system units only. It no longer creates the `friendsnet` system user or `/var/lib/friendsnet` provider/lighthouse directories by default.

The existing provider/lighthouse system units move to `deploy/systemd/system-wide/` for operators who want the old shape. `SYSTEM_WIDE=1 deploy/install.sh` (or a separate documented script) installs them and creates the system user/directories. Packaging installs the agent units by default and carries the system-wide units as optional files.

This is a breaking change for root deployments; the migration is to pass the old `--dir` values or opt into the system-wide install.

### D6. Four component guides

Consolidate docs to:

- `docs/provider.md` — install, initialize, run, networks, invites, hosts, backup
- `docs/agent.md` — install, join, expose, service, leave
- `docs/lighthouse.md` — native/user-service lighthouse, claim flow, ports, Nebula ownership
- `docs/lighthouse-docker.md` — container bundle

Remove `docs/quickstart.md`, `docs/enrollment-guide.md`, and `docs/deployment.md`. Their unique content moves into the four guides:

- quickstart device steps → `agent.md`
- end-to-end provider/lighthouse flow → split across `provider.md`, `lighthouse.md`, and `agent.md`
- deployment shapes, NAT, firewall, backup, upgrades → the corresponding component guide

Update `README.md`, `AGENTS.md`, and cross-links. `docs/docs_test.go` does not parse these guides directly, but examples must stay consistent with the CLI.

## Risks / Trade-offs

- **User manager or linger is unavailable** → Keep the unit file, print manual `systemctl --user` and `loginctl` commands, and never fail identity creation.
- **Home-directory hardening regressions** → Explicitly omit `ProtectHome`/`ProtectSystem`/`StateDirectory` from generated units and test the rendered output.
- **Unprivileged port binding fails** → Validate ports below 1024 during interactive and non-interactive init with an actionable error.
- **Service name collision for multiple lighthouses** → Refuse to overwrite a unit pointing at another directory; require a distinct `--name`.
- **Existing root deployments break after the default change** → Document the directory move and keep the system-wide units available under `deploy/systemd/system-wide/`.
- **Tests touch the real user manager** → Make `--no-service` the explicit test path and add a test that asserts no unit file is written.
- **Password prompt dependency** → `golang.org/x/term` is a small pure-Go addition; alternatively a generated password remains the default and `--password` covers automation.
- **Docs consolidation loses discoverability** → Keep `README.md` links and cross-link the four guides from each other.

## Migration Plan

1. Existing provider/lighthouse users: keep the old service running, install the new binary, and either pass the old `--dir` or move state to the XDG location. Re-run `fnd init` / `fnl init` to generate a user unit if desired.
2. Root deployments: set `SYSTEM_WIDE=1` during install and keep the existing `/var/lib/friendsnet` directories.
3. Agent deployments are unchanged; only the printed `fn join` guidance is corrected to include the system directory.
4. Rollback: stop the user service, reinstall the previous binary, and restart the previous system unit or manual process. Provider/lighthouse state format does not change.

## Open Questions

None that affect the specs or task breakdown. The exact `golang.org/x/term` adoption and the shell-style of the system-wide opt-in script can be settled during implementation without changing the contract.
