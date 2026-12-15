# Design

## Context

See `proposal.md` — Why. Today `make dist` emits only binaries, `deploy/install.sh`
is source-tree-relative and installs all binaries plus agent units, and
`fnd init` / `fnl init` install systemd user units using Go code in
`internal/userservice`. The provider and lighthouse are unprivileged user
services with XDG state; the agent `fn` is the only root system service.

Unit installation depends on values discovered at install time (binary path,
data directory, lighthouse instance name, binary location for Nebula), so the
installer must render concrete units rather than ship one static provider and
lighthouse unit.

## Goals / Non-Goals

**Goals:**

- Make the extracted release tarball self-contained: binaries, `install.sh`,
  and unit templates.
- Give the installer one privilege-split flow that installs and enables
  selected components without starting uninitialized services.
- Leave `init`/first-run commands responsible only for state, not systemd.
- Simplify `fnl` to a hand-written `config.json` plus automatic first-run state
  initialization.

**Non-Goals:**

- Installing Nebula itself or any OS package.
- Supporting non-systemd service managers.
- Changing provider/lighthouse network protocols or state formats.
- Supporting system-wide provider/lighthouse deployments.

## Decisions

### D1. Bundle layout and template resolution

`make dist` copies `deploy/install.sh` to the bundle root and
`deploy/systemd/` to `systemd/` beside the binaries:

```text
friendsnet-linux-<arch>/
  fnd fn fnl install.sh
  systemd/
    friendsnet-provider.service.in
    friendsnet-lighthouse.service.in
    friendsnet-agent.service.in
    friendsnet-nebula@.service.in
```

`install.sh` resolves `SCRIPT_DIR` from itself and uses
`$SCRIPT_DIR/systemd` as its template directory; in the repository
`deploy/install.sh` sees `deploy/systemd/` the same way. Templates use simple
placeholder substitution (binary, prefix, data dir, instance name, nebula path),
rendered with `sed` into the target unit directory. The source templates are not
valid units until rendered; `packaging/nfpm.yaml` only ships binaries (the
system-wide optional unit entries are removed) and docs point at the installer
for units.

Alternatives considered: embedding unit heredocs in the shell script (single
file, but no visible unit files in the bundle) and copying static units (cannot
carry user paths or instance names).

### D2. Installer selection and privilege split

- Positional component names are the script interface (`fn`, `fnd`, `fnl`);
  an optional `--components a,b` alias is accepted. On a TTY with no selection
  the script shows a numbered multi-select; off a TTY with no selection it
  exits with usage rather than installing everything.
- Non-root invocation installs `fnd`/`fnl` directly under
  `PREFIX` (default `$HOME/.local`), writes units under
  `$XDG_CONFIG_HOME/systemd/user` (fallback `$HOME/.config/systemd/user`), runs
  `systemctl --user daemon-reload` and `systemctl --user enable <unit>`, and
  attempts `loginctl enable-linger "$USER"` best-effort. It never starts units.
- If `fn` is selected without root, the script re-invokes itself through `sudo`
  with a root-only phase flag and only the `fn` options. Root invocation with
  `fnd`/`fnl` selected exits with an error.
- Root `fn` phase installs into `/usr/local/bin` and `/etc/systemd/system`,
  detects `nebula` via `NEBULA_BIN` or `command -v nebula` (fallback
  `/usr/bin/nebula`), warns when missing, reloads systemd, and enables
  `friendsnet-agent.service` without starting it.
- Installer options: `--provider-dir` / `$FND_DIR`, `--lighthouse-name`
  (default `lighthouse`), `--lighthouse-dir` / `$FNL_DIR`, `--prefix`,
  `--nebula-bin`. When installing `fnl` interactively it prompts for the
  lighthouse instance name; non-interactive values come from flags/env/defaults.
  Instance names are sanitized the same way existing unit names are, and an
  existing unit whose `ExecStart` points at another directory is refused.

Alternatives considered: one-root-invocation script writing user units for
`SUDO_USER` (fragile cross-user systemd/DBus handling); requiring two separate
scripts (worse UX than one script with a sudo handoff).

### D3. Unit installation is separate from state initialization

Units are enabled but not started because `fnd serve` and `fnl serve` cannot run
until state exists. `fnd init` keeps its identity/prompt flow, drops
`--service`/`--no-service` and unit collision logic, and prints the agent
join/start guidance. `internal/userservice` is deleted. `fnd init` writes to the
same directory the installer's provider unit references by default; custom dirs
must match the installer flag.

### D4. Lighthouse config and state initialization

Remove `fnl init` and all of its flags/prompts. `fnl serve`:

1. Loads `config.json`; if missing or invalid, returns an actionable error with
   the resolved path and a minimal example such as
   `{"public_host": "lh.example.net"}`. `ApplyDefaults` supplies the rest.
2. If `state.json` is absent, generates the instance identity keypair, Nebula
   keypair, and self-signed claim TLS certificate and saves state atomically.
   It never creates a claim code.
3. Serves normally.

Only `serve` auto-initializes. Other local commands that encounter missing state
return a “not initialized; start `fnl serve`” error without creating files. The
`lighthouse.Init` option-heavy API is replaced by an internal state-ensure
helper driven by the loaded config; legacy single-binding migration stays in
`Open`. `fnl` retains `--dir` precedence `--dir` > `$FNL_DIR` > XDG default. The
installed user unit passes `--nebula-mode child`, so `fnl` config no longer needs
init-time mode forcing; there is no init-time privileged-port special case.

Alternative considered: auto-initializing on any command (read-only commands
would create keys as a side effect).

### D5. Container entrypoint

`deploy/docker/fnl-entrypoint.sh` renders `config.json` from the existing
`FNL_*` environment variables only when `config.json` is missing, then execs
`fnl serve`. If `FNL_AUTO_INIT=0` and `config.json` is missing it exits telling
the operator to provide a config instead of invoking the removed `fnl init`.
Existing configs are never overwritten; state auto-initialization is performed
by `fnl serve` in all cases. Missing `FNL_PUBLIC_HOST` on an empty volume keeps
its actionable error. `FNL_AUTO_INIT` now controls config rendering rather than
state initialization.

### D6. Removed system-wide path

Delete `deploy/systemd/system-wide/`, the installer's `SYSTEM_WIDE` branch and
system-user/`/var/lib/friendsnet/provider|lighthouse` setup, packaging entries
for those units, and docs/checklist references. Only the `fn` system service and
its Nebula template remain system units.

## Risks / Trade-offs

- **Installer directory/name disagrees with later hand-written config or
  `fnd init --dir`** → Installer prints the exact paths it installed; unit
  collision refusal prevents silently changing an existing service's directory;
  docs show matching flags.
- **User manager unavailable when enabling units** → Keep the written unit and
  print manual `systemctl --user enable` / `loginctl enable-linger` commands.
- **Sudo handoff loses arguments or PATH** → Re-exec the script by absolute path
  with quoted root-phase arguments; accept `NEBULA_BIN` override and fall back
  to a documented default path.
- **`fnl init` removal breaks existing setup scripts and container docs** →
  Update smoke, Docker e2e, image tests, examples, and docs in the same change;
  the error path points to `config.json` requirements.
- **Config edge cases in the shell entrypoint** → Cover empty volume, existing
  config without state, existing state restart, missing host, and
  `FNL_AUTO_INIT=0` cases in the image smoke test.
- **Legacy deployments** → Operators with system-wide units or old `fnl init`
  workflows follow the migration notes; state format does not change.

## Migration Plan

1. Existing user-service installs: install the new binaries with the bundle
   installer, keeping the same lighthouse instance name/directory; the installer
   replaces the unit and re-enables it. Existing `config.json`/state continue to
   work; `fnl serve` only initializes state when missing.
2. Existing `fnl init` users: stop using the removed command; ensure
   `config.json` exists (the old file is already valid) and start `fnl serve`.
3. Legacy system-wide provider/lighthouse hosts: stop/remove old root units and
   move state to a user XDG directory (or run the binaries manually); the
   `SYSTEM_WIDE` install is intentionally gone.
4. Rollback: reinstall the previous binary and use the previous `fnl init` path
   if needed; state and config formats are unchanged.

## Open Questions

None.
