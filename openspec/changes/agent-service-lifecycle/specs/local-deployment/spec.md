# Spec Delta

## MODIFIED Requirements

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
