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

- **WHEN** an operator runs `fnl init` without a directory flag or `FNL_DIR`
- **THEN** lighthouse state is created under `~/.local/share/friendsnet/lighthouse`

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

`fnd init` and `fnl init` SHALL prompt for missing setup values when standard
input and output are terminals. Non-terminal input and an explicit `--yes` MUST
use flags and defaults without prompting, so scripts and tests remain
non-interactive.

#### Scenario: Provider prompts on a terminal

- **WHEN** an operator runs `fnd init` interactively
- **THEN** it prompts for the provider name, data directory, admin address, password handling, and whether to install the user service

#### Scenario: Lighthouse prompts on a terminal

- **WHEN** an operator runs `fnl init` interactively
- **THEN** it prompts for the instance name, public host, claim port, transfer range, UDP port, and whether to install the user service

#### Scenario: Non-terminal execution does not prompt

- **WHEN** `fnd init` or `fnl init` runs with non-terminal input and no `--yes`
- **THEN** it uses the supplied flags and defaults and exits without reading input

#### Scenario: --yes suppresses prompts

- **WHEN** the operator passes `--yes`
- **THEN** initialization completes without prompting even on a terminal

### Requirement: systemd user service lifecycle

On a supported systemd host, initialization SHALL install and start a systemd
user service for the provider or lighthouse when service installation is
selected: confirmed interactively, or requested with `--service`. It MUST NOT
attempt service management for a non-interactive run without `--service`, MUST
NOT install or run anything when `--no-service` is set, MUST NOT require root,
and MUST NOT create a system user, system unit, or `/var/lib/friendsnet`
directory for either component.

#### Scenario: Fresh provider install starts the service

- **WHEN** `fnd init` completes with service installation enabled
- **THEN** a user unit is written under the systemd user configuration directory and the service is enabled and started

#### Scenario: Fresh lighthouse install starts the service

- **WHEN** `fnl init` completes with service installation enabled
- **THEN** a user unit is written and the lighthouse service is enabled and started

#### Scenario: --no-service skips service management

- **WHEN** initialization runs with `--no-service`
- **THEN** no unit file is written and no systemd command is run

#### Scenario: User manager is unavailable

- **WHEN** the systemd user manager cannot be reached
- **THEN** initialization keeps the generated unit file, reports the manual `systemctl --user` commands, and still succeeds

#### Scenario: Boot start requires linger

- **WHEN** the service is installed and `loginctl enable-linger` succeeds
- **THEN** the service can start at boot without an interactive login

#### Scenario: Linger cannot be enabled

- **WHEN** enabling linger is refused
- **THEN** initialization warns and prints the command the operator must run to allow boot start

#### Scenario: Existing provider is re-initialized

- **WHEN** `fnd init` runs against an already initialized provider directory
- **THEN** it does not replace the provider identity and offers only to refresh or install the user service

### Requirement: Home-compatible service units

Generated user units SHALL reference absolute binary and state paths and MUST
NOT depend on `/var/lib/friendsnet`, `StateDirectory=`, `ProtectHome=`, or
root-only service directives. The service MUST run as the invoking user.

#### Scenario: Generated unit starts from the home directory

- **WHEN** the service is started by the user manager
- **THEN** it opens the configured data directory directly and does not require a system state directory

#### Scenario: Hardening does not hide home state

- **WHEN** a user unit is rendered
- **THEN** it omits filesystem restrictions that would make the home-directory data inaccessible

#### Scenario: A unit serving another directory is refused

- **WHEN** the target user unit already points at a different data directory
- **THEN** initialization refuses to overwrite it and reports the directory the unit serves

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

Provider and lighthouse initialization MUST NOT install, enable, or run the
device agent. It SHALL print the device-side commands for joining and enabling
the agent's system service.

#### Scenario: Provider init prints agent guidance

- **WHEN** `fnd init` completes
- **THEN** it prints the `fn join` and `systemctl enable --now friendsnet-agent` commands without executing them

#### Scenario: Agent remains a system service

- **WHEN** the operator follows the printed guidance
- **THEN** the agent runs as a privileged system service with its established state directory

### Requirement: Non-interactive script safety

Test and automation entry points SHALL disable interactive prompting and user
service management so they cannot modify the invoking user's systemd
configuration.

#### Scenario: Smoke test leaves the user manager untouched

- **WHEN** the repository smoke test initializes a provider or lighthouse
- **THEN** it passes non-interactive and no-service options and writes no unit file
