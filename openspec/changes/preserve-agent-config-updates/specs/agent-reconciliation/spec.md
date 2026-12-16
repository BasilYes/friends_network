# Spec Delta

## ADDED Requirements

### Requirement: Serialized configuration updates

The agent SHALL serialize every write to `<agent-dir>/config.json` with an exclusive advisory lock and reload the latest on-disk configuration before applying a change. Concurrent `fn join`, `fn leave`, `fn expose`, and daemon reconciliation passes MUST NOT overwrite each other's configuration changes.

#### Scenario: Join survives a daemon reconciliation pass

- **WHEN** `fn join` adds a membership while `fn daemon` is running
- **THEN** the membership is still present in `config.json` after the daemon's next pass

#### Scenario: Leave is not undone by the daemon

- **WHEN** `fn leave` removes one membership while `fn daemon` is running
- **THEN** the removed membership stays absent and other memberships remain intact

#### Scenario: Concurrent CLI changes are preserved

- **WHEN** separate CLI commands modify different memberships or provider records concurrently
- **THEN** all of their changes are present after both complete

### Requirement: Reconciliation observation merge

Reconciliation SHALL persist daemon-owned membership observations by merging into the freshest on-disk configuration rather than saving the snapshot loaded at daemon startup. It MUST NOT resurrect a membership removed during the pass and MUST NOT replace a membership state with a lower applied revision.

#### Scenario: Removed membership is not resurrected

- **WHEN** a membership is removed while a reconciliation pass for it is in flight
- **THEN** pass completion does not recreate its configuration record

#### Scenario: Newer revision is not regressed

- **WHEN** another process records a newer applied revision during a reconciliation pass
- **THEN** pass completion preserves the newer revision

#### Scenario: Membership added while the daemon runs is picked up

- **WHEN** a membership is written to `config.json` on disk while `fn daemon` is running
- **THEN** the next reconciliation pass loads and reconciles that membership
