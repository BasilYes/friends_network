# Spec Delta

## MODIFIED Requirements

### Requirement: Leave membership

The agent SHALL support leaving a membership by disabling and stopping that instance's unit and removing its local state, optionally requesting revocation from the provider, without affecting other memberships. If disabling or stopping the unit fails, the agent SHALL report the error and preserve the membership so the operation can be retried.

#### Scenario: Leave one network

- **WHEN** the owner leaves one membership
- **THEN** the agent disables and stops only that instance's service and removes its state

#### Scenario: Other memberships continue

- **WHEN** one membership is removed
- **THEN** the remaining memberships keep running

#### Scenario: Service disable failure preserves the membership

- **WHEN** the membership service cannot be disabled or stopped
- **THEN** the agent reports the error and leaves the membership configuration and files intact

## ADDED Requirements

### Requirement: Membership service lifecycle

The agent SHALL manage each membership's service unit enabled state using configurable device-local commands (default `systemctl enable --now %s` on enable and `systemctl disable --now %s` on disable). Applying a membership SHALL ensure its unit is enabled before reload or restart, and an enable failure SHALL abort the apply and restore the previous configuration.

#### Scenario: Join enables the membership unit

- **WHEN** the agent applies a new membership
- **THEN** it runs the configured enable command for the membership's service unit before reloading or restarting the instance

#### Scenario: Enable failure aborts the apply

- **WHEN** the configured enable command fails while applying a membership
- **THEN** the agent restores the previous configuration, does not advance the applied revision, and reports the error

#### Scenario: Leave disables the membership unit

- **WHEN** the owner leaves a membership
- **THEN** the agent runs the configured disable command for that membership's service unit before removing its directory and state
