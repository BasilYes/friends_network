# Spec Delta

## ADDED Requirements

### Requirement: Nebula process ownership

The lighthouse SHALL use configured `nebula_start_command`,
`nebula_reload_command`, and `nebula_stop_command` when present. Otherwise it
SHALL supervise Nebula as a child when no systemd init is running, unless an
explicit `nebula_mode` or `--nebula-mode` setting selects child supervision.
It SHALL start Nebula only after configuration validation, reload it on
configuration updates, stop it on revocation and shutdown, and restart it
after an unexpected exit with backoff.

#### Scenario: Explicit commands take precedence

- **WHEN** the lighthouse has configured Nebula process commands
- **THEN** it runs those commands and does not start its own child process

#### Scenario: Systemd deployment without commands

- **WHEN** no Nebula process commands are configured, systemd is running, and
  no explicit supervision mode is set
- **THEN** the lighthouse does not start a child process and reports that the
  deployment unit is responsible for Nebula

#### Scenario: No external supervisor is available

- **WHEN** no Nebula process commands are configured and systemd is not running
- **THEN** the lighthouse starts Nebula as a child only after configuration
  validation succeeds

#### Scenario: Configuration update reloads the child

- **WHEN** the provider publishes a valid configuration update while the
  lighthouse supervises Nebula
- **THEN** the lighthouse signals the child to reload and restarts it if it
  exits

#### Scenario: Revocation stops the child

- **WHEN** either side revokes the lighthouse association
- **THEN** the supervised Nebula child is stopped before the association is
  removed

#### Scenario: Unexpected child exit is recovered

- **WHEN** the supervised Nebula process exits unexpectedly while provisioned
- **THEN** the lighthouse restarts it with increasing delay between attempts

#### Scenario: Shutdown stops the child

- **WHEN** the lighthouse process receives a termination signal
- **THEN** it stops the supervised Nebula child before exiting

### Requirement: Atomic configuration application

The lighthouse SHALL install a provisioned Nebula configuration atomically. A
running Nebula instance SHALL observe either the previous complete configuration
or the new complete configuration, never a partial write.

#### Scenario: Update does not expose a partial file

- **WHEN** a configuration update is applied while Nebula is running
- **THEN** Nebula reads a complete configuration at every reload point

#### Scenario: Invalid update keeps the previous configuration

- **WHEN** a provisioned configuration fails validation
- **THEN** the previous configuration remains installed and Nebula is not
  restarted with the invalid update
