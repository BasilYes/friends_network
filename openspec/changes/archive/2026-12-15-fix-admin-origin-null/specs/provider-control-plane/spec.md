# Spec Delta

## ADDED Requirements

### Requirement: Administrative request origin validation

State-changing administrative requests SHALL reject a present `Origin` naming a foreign origin. Because administrative responses mandate a no-referrer policy, an opaque `Origin: null` SHALL proceed only when Fetch Metadata reports `Sec-Fetch-Site: same-origin`; a missing or different `Sec-Fetch-Site` MUST be rejected. Requests without an `Origin` header MAY proceed.

#### Scenario: Foreign origin is rejected

- **WHEN** a state-changing administrative request carries an `Origin` naming another origin
- **THEN** the provider rejects it with no state change

#### Scenario: Matching origin proceeds

- **WHEN** a state-changing administrative request carries an `Origin` matching the request host
- **THEN** the origin check passes and the remaining request checks apply

#### Scenario: Opaque origin with same-origin metadata proceeds

- **WHEN** a browser form POST on a no-referrer page carries `Origin: null` and `Sec-Fetch-Site: same-origin`
- **THEN** the origin check passes and sign-in or the mutation proceeds subject to the session and request-token checks

#### Scenario: Opaque origin without same-origin metadata is rejected

- **WHEN** a request carries `Origin: null` with `Sec-Fetch-Site` missing or naming `same-site`, `cross-site`, or `none`
- **THEN** the provider rejects it with no state change

#### Scenario: Absent origin proceeds

- **WHEN** a state-changing administrative request carries no `Origin` header
- **THEN** the origin check passes
