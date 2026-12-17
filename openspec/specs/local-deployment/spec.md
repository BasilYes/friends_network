# local-deployment Specification

## Purpose

Defines how the provider and lighthouse are installed and run by an ordinary
user: their default state locations, interactive initialization, systemd user
service lifecycle, unprivileged lighthouse Nebula supervision, and the boundary
with the privileged device agent.

## Requirements

### Requirement: User-owned default state directories

The provider and lighthouse SHALL default to user-writable directories under
`$XDG_DATA_HOME/friendsnet`, falling back to `~/.local/share/friendsnet` when
`XDG_DATA_HOME` is unset. When neither `XDG_DATA_HOME` nor a home directory
can be determined, they SHALL fall back to `./data/<component>`, keeping a
shell without `HOME` usable. `FND_DIR`, `FNL_DIR`, and explicit `--dir` values
MUST override the default.

#### Scenario: Provider uses the XDG data directory

- **WHEN** an operator runs `fnd init` without a directory flag or `FND_DIR`
- **THEN** provider state is created under `~/.local/share/friendsnet/provider`

#### Scenario: Lighthouse uses the XDG data directory

- **WHEN** an operator runs a lighthouse command without `--dir` or `FNL_DIR`
- **THEN** it uses `~/.local/share/friendsnet/lighthouse`

#### Scenario: XDG_DATA_HOME is honored

- **WHEN** `XDG_DATA_HOME` is set
- **THEN** the provider and lighthouse default below that directory instead of `~/.local/share`

#### Scenario: Missing HOME falls back to the relative default

- **WHEN** neither `XDG_DATA_HOME` nor `HOME` is set
- **THEN** the provider and lighthouse default to `./data/provider` and `./data/lighthouse`

#### Scenario: Explicit directory wins

- **WHEN** the operator passes `--dir` or sets `FND_DIR`/`FNL_DIR`
- **THEN** the explicit value is used unchanged

### Requirement: Interactive initialization

`fnd init` SHALL prompt for missing setup values when standard input and output
are terminals. Non-terminal input and an explicit `--yes` MUST use flags and
defaults without prompting, so scripts and tests remain non-interactive. The
lighthouse MUST NOT have an initialization command or setup prompts; its
configuration is supplied through `config.json`.

#### Scenario: Provider prompts on a terminal

- **WHEN** an operator runs `fnd init` interactively
- **THEN** it prompts for the provider name, data directory, admin address, and password handling, and does not ask about service installation

#### Scenario: Lighthouse prompts on a terminal

- **WHEN** an operator runs a `fnl` command on a terminal
- **THEN** it does not prompt for setup values or service installation, because configuration is supplied through `config.json`

#### Scenario: Lighthouse has no initialization prompt

- **WHEN** an operator needs a lighthouse instance
- **THEN** configuration is written directly to `config.json` and `fnl serve` does not prompt for setup values

#### Scenario: Non-terminal execution does not prompt

- **WHEN** `fnd init` runs with non-terminal input and no `--yes`
- **THEN** it uses the supplied flags and defaults and exits without reading input

#### Scenario: --yes suppresses prompts

- **WHEN** the operator passes `--yes` to `fnd init`
- **THEN** initialization completes without prompting even on a terminal

### Requirement: Home-compatible service units

Installer-written user units SHALL reference absolute binary and state paths and
MUST NOT depend on `/var/lib/friendsnet`, `StateDirectory=`, `ProtectHome=`, or
root-only service directives. The service MUST run as the installing user.

#### Scenario: Generated unit starts from the home directory

- **WHEN** the installer-generated provider or lighthouse user service starts
- **THEN** it opens the configured data directory directly and does not require a system state directory

#### Scenario: Hardening does not hide home state

- **WHEN** a user unit is installed by the release installer
- **THEN** it omits filesystem restrictions that would make the home-directory data inaccessible

#### Scenario: A unit serving another directory is refused

- **WHEN** the target user unit already points at a different data directory
- **THEN** the installer refuses to overwrite it and reports the directory the unit serves

### Requirement: Unprivileged lighthouse Nebula supervision

When the lighthouse runs as a user service, it SHALL supervise its Nebula
process as a child even when a systemd init is present. The rendered Nebula
configuration MUST keep `tun` disabled, and the deployment MUST NOT require a
root Nebula unit or `nebula_*_command` configuration.

#### Scenario: User-service lighthouse starts Nebula

- **WHEN** a lighthouse configured for child supervision starts under `systemctl --user`
- **THEN** it starts and supervises Nebula without elevated capabilities

#### Scenario: Explicit supervision mode overrides detection

- **WHEN** child supervision is configured while systemd is running
- **THEN** the lighthouse starts its Nebula child instead of assuming systemd owns it

#### Scenario: Provisioning reloads the child

- **WHEN** an accepted claim or state update changes the Nebula configuration
- **THEN** the lighthouse validates the configuration and reloads its child process

#### Scenario: Revocation stops the child

- **WHEN** the provider association is revoked
- **THEN** the lighthouse stops its Nebula child and closes the transfer port

### Requirement: Privileged agent boundary

Provider and lighthouse commands MUST NOT install, enable, or run the device
agent. The release installer SHALL install the agent only when `fn` is
selected, and `fnd init` SHALL print the device-side command for joining while
leaving the agent service lifecycle to the installer.

#### Scenario: Provider init prints agent guidance

- **WHEN** `fnd init` completes
- **THEN** it prints the `fn join` command without executing it and without requiring the operator to start the agent service

#### Scenario: Agent remains a system service

- **WHEN** the operator selects `fn` in the release installer and follows the printed guidance
- **THEN** the agent runs as a privileged system service with its established state directory

### Requirement: Non-interactive script safety

Test and automation entry points SHALL disable interactive prompting and MUST
NOT install systemd units or invoke `systemctl`/`loginctl`, so they cannot
modify the invoking user's systemd configuration.

#### Scenario: Smoke test leaves the user manager untouched

- **WHEN** the repository smoke test initializes a provider or runs a lighthouse
- **THEN** it writes no unit file and runs no systemd command

### Requirement: Release installer component selection

The release bundle installer SHALL let the operator select `fn`, `fnd`, and
`fnl` and install only the selected components. Without arguments on a terminal
it SHALL present a component selection prompt; without arguments off a terminal
it MUST fail instead of guessing. Positional component names MUST work
non-interactively.

#### Scenario: Interactive component selection

- **WHEN** the operator runs `install.sh` with no arguments on a terminal
- **THEN** it prompts for the components to install and installs only those selected

#### Scenario: Non-interactive invocation requires selection

- **WHEN** `install.sh` runs without arguments and without a terminal
- **THEN** it exits with an error instead of installing any component

#### Scenario: Scriptable component selection

- **WHEN** the operator runs `install.sh fnd fnl`
- **THEN** only `fnd` and `fnl` are installed and no prompt is shown

### Requirement: Installer privilege split

The installer SHALL preserve unprivileged provider and lighthouse deployment.
When run without root, it SHALL install selected `fnd`/`fnl` components as the
invoking user and, if `fn` is also selected, re-invoke only the `fn` installation
through `sudo`. When run as root, it SHALL allow only `fn` and MUST reject
`fnd` or `fnl`.

#### Scenario: Unprivileged provider and lighthouse install

- **WHEN** an ordinary user selects `fnd` and `fnl` in the installer
- **THEN** the installer writes no system files and does not request root

#### Scenario: Privileged agent phase uses sudo

- **WHEN** an ordinary user selects `fn` together with `fnd` or `fnl`
- **THEN** the installer prompts for privilege only for the `fn` phase and installs the other components as the invoking user

#### Scenario: Root invocation rejects user services

- **WHEN** the installer runs as root and `fnd` or `fnl` is selected
- **THEN** it exits with an actionable error and installs none of those components

### Requirement: Installer-owned user service units

For selected `fnd` and `fnl` components the installer SHALL install binaries
under the user prefix, render concrete systemd user units with absolute binary
and data paths, reload the user manager, enable the units, and enable linger
best-effort. It MUST NOT start the units, and it SHALL print the command to
start them after initialization.

#### Scenario: Provider user unit is installed and enabled

- **WHEN** the installer installs `fnd` as an ordinary user
- **THEN** it writes `friendsnet-provider.service`, reloads the user manager, enables it without starting it, and attempts to enable linger

#### Scenario: Lighthouse user unit uses child Nebula supervision

- **WHEN** the installer installs `fnl` for a named instance
- **THEN** it writes `friendsnet-lighthouse-<name>.service` with `--dir` and `--nebula-mode child` and enables it without starting it

#### Scenario: Installer reports missing Nebula

- **WHEN** the installer installs `fnl` and no `nebula` executable is found
- **THEN** it warns the operator but still installs the lighthouse binary and unit

### Requirement: Installer-owned privileged agent units

When `fn` is selected, the installer SHALL install the agent binary and system
units under root-owned paths, render the Nebula template with the detected
`nebula` executable path, warn when Nebula is missing, reload the system manager,
and enable and start the agent unit.

#### Scenario: Agent system units are installed

- **WHEN** the installer performs the root `fn` phase
- **THEN** it installs `fn`, `friendsnet-agent.service`, and `friendsnet-nebula@.service`, reloads systemd, and enables and starts `friendsnet-agent.service`

#### Scenario: Nebula unit uses detected path

- **WHEN** `nebula` is found while installing `fn`
- **THEN** the installed `friendsnet-nebula@.service` invokes that absolute path

#### Scenario: Missing Nebula warns on agent install

- **WHEN** `nebula` is not found while installing `fn`
- **THEN** the installer warns the operator and completes installation with the fallback Nebula path

### Requirement: Retired system-wide provider and lighthouse deployment

The project MUST NOT provide or install system-wide root-owned provider or
lighthouse units, a `friendsnet` system user for them, or a `SYSTEM_WIDE`
installer option. Provider and lighthouse deployment is always the user-service
shape.

#### Scenario: System-wide option is absent

- **WHEN** an operator inspects the installer and bundled assets
- **THEN** no system-wide provider/lighthouse units or `SYSTEM_WIDE` switch are provided

### Requirement: Lighthouse configuration and first-run state initialization

`fnl` MUST NOT provide an `init` subcommand. `fnl serve` SHALL require an
existing `config.json`, fail with its path and a minimal example when missing or
invalid, and auto-initialize `state.json` (instance identity, Nebula keypair,
self-signed TLS certificate) when absent. Other commands MUST NOT create state.

#### Scenario: Missing config fails clearly

- **WHEN** `fnl serve` runs in a directory without `config.json`
- **THEN** it exits with an actionable error naming the path and showing a minimal config example, and creates no state

#### Scenario: First serve initializes state

- **WHEN** `fnl serve` runs with a valid hand-written `config.json` and no `state.json`
- **THEN** it generates the instance identity, Nebula keypair, and self-signed TLS certificate, saves `state.json`, and serves without generating a claim code

#### Scenario: Subsequent serve reuses state

- **WHEN** `fnl serve` runs again with existing state
- **THEN** it keeps the existing identity and state and starts serving

#### Scenario: Other commands do not initialize state

- **WHEN** a local command other than `fnl serve` opens a directory with no `state.json`
- **THEN** it reports that the instance is not initialized and does not create keys or state

#### Scenario: Init command is removed

- **WHEN** the operator invokes `fnl init`
- **THEN** the CLI reports an unknown command instead of initializing an instance

### Requirement: Device agent default directory

Every `fn` command SHALL default to `$FN_DIR` when set, else
`/var/lib/friendsnet/agent`, matching the installed `friendsnet-agent.service`
and `friendsnet-nebula@.service` units. An explicit `--dir` MUST override both.
`fnd` and `fnl` SHALL keep their user-owned XDG defaults.

#### Scenario: Join uses the installed agent directory

- **WHEN** an operator runs `sudo fn join` without `--dir` or `FN_DIR` from any working directory
- **THEN** the membership, keys, and configuration are written under `/var/lib/friendsnet/agent` and the enabled Nebula unit's configuration path matches that directory

#### Scenario: Other fn commands share the default

- **WHEN** an operator runs `fn status`, `fn sync`, `fn leave`, `fn expose`, or `fn provider ls` without `--dir` or `FN_DIR`
- **THEN** the command opens `/var/lib/friendsnet/agent`

#### Scenario: Explicit directory wins

- **WHEN** the operator passes `--dir DIR` or sets `FN_DIR`
- **THEN** the explicit value is used unchanged by every `fn` command

#### Scenario: Unprivileged misuse fails clearly

- **WHEN** a user without access to `/var/lib/friendsnet/agent` runs an `fn` command without `--dir` or `FN_DIR`
- **THEN** the command fails with a permission error instead of creating a CWD-relative `./data/fn` directory

### Requirement: Nebula unit namespace setup

The installed `friendsnet-nebula@.service` template MUST NOT declare
`ReadWritePaths=` entries for the membership directory that can fail
mount-namespacing setup when the path is absent. It SHALL retain the remaining
hardening: `ProtectSystem=full`, `ProtectHome=true`, `PrivateTmp=true`,
capability bounding and ambient `CAP_NET_ADMIN`/`CAP_NET_BIND_SERVICE`,
`NoNewPrivileges=true`, `RestrictAddressFamilies=`, and `/dev/net/tun` access.

#### Scenario: Missing membership path does not fail namespacing

- **WHEN** a membership instance's configuration directory is absent
- **THEN** systemd sets up the unit namespace and launches Nebula, which reports the missing configuration instead of the unit exiting with `226/NAMESPACE`

#### Scenario: Membership instance keeps TUN access under the sandbox

- **WHEN** a membership instance starts with its configuration present
- **THEN** Nebula runs with the retained filesystem, capability, and `/dev/net/tun` restrictions
