# Spec Delta

## ADDED Requirements

### Requirement: Serialized configuration updates

The agent SHALL serialize every production write to `<agent-dir>/config.json` with an exclusive advisory lock and reload the latest on-disk configuration before applying a change. Concurrent `fn join`, `fn leave`, `fn expose`, `Agent.Open`, and daemon reconciliation passes MUST NOT overwrite each other's configuration changes. Unlocked snapshot helpers MUST NOT be used by production paths.

#### Scenario: Join survives a daemon reconciliation pass

- **WHEN** `fn join` adds a membership while `fn daemon` is running
- **THEN** the membership is still present in `config.json` after the daemon's next pass

#### Scenario: Leave is not undone by the daemon

- **WHEN** `fn leave` removes one membership while `fn daemon` is running
- **THEN** the removed membership stays absent and other memberships remain intact

#### Scenario: Concurrent CLI changes are preserved

- **WHEN** separate CLI commands modify different memberships or provider records concurrently
- **THEN** all of their changes are present after both complete

#### Scenario: Concurrent first open preserves an update

- **WHEN** `Agent.Open` creates or loads the config concurrently with an update
- **THEN** the update's membership is still present in `config.json`

### Requirement: Serialized exposure updates

The agent SHALL serialize every production write to `<agent-dir>/expose.yaml` with an exclusive advisory lock and reload the latest document before applying a change. Concurrent `fn expose add` or `fn expose rm` commands MUST preserve each other's exposure entries.

#### Scenario: Concurrent additions both survive

- **WHEN** two `fn expose add` commands add entries for different memberships concurrently
- **THEN** both entries are present in `expose.yaml` after both complete

### Requirement: Unique TUN assignment

Memberships MUST NOT share a TUN device name. `fn join` SHALL validate duplicate memberships and conflicts against the latest on-disk configuration under the config lock and allocate the next free TUN when a concurrent join claimed the chosen name.

#### Scenario: Concurrent joins do not share a TUN

- **WHEN** two `fn join` commands enroll different memberships concurrently
- **THEN** both succeed and their persisted memberships have distinct TUN names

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
