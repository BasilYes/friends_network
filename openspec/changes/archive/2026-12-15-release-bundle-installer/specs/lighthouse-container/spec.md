# Spec Delta

## MODIFIED Requirements

### Requirement: First-run initialization from environment

When the state directory has no `state.json`, the container entrypoint SHALL
render `config.json` from environment configuration only if `config.json` is
missing, then exec `fnl serve`, which auto-initializes the lighthouse state. It
MUST NOT generate a claim code or print a claim URL. It SHALL log how to mint
one manually. An initialized directory SHALL NOT be initialized again on
restart.

#### Scenario: Empty volume is initialized

- **WHEN** the container starts with an empty state volume and a public host is
  configured
- **THEN** the entrypoint writes `config.json`, `fnl serve` creates the
  lighthouse identity and state, logs the manual claim-code command, and starts
  serving without a claim URL

#### Scenario: Existing state is reused

- **WHEN** the container restarts with an initialized state volume
- **THEN** it skips initialization and serves the existing instance without
  minting a claim code

#### Scenario: Existing config is preserved

- **WHEN** the state volume has a `config.json` but no `state.json`
- **THEN** the entrypoint does not overwrite the config and `fnl serve`
  initializes state from it

#### Scenario: Missing public host fails clearly

- **WHEN** the state volume has no `config.json`, no public host is configured,
  and automatic configuration is enabled
- **THEN** the container exits with an actionable error instead of serving an
  unusable instance

#### Scenario: Automatic initialization can be refused

- **WHEN** automatic initialization is disabled and the state volume has no
  `config.json`
- **THEN** the container exits with instructions to provide `config.json`
  instead of rendering one or invoking a removed init command
