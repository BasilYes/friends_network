# Spec Delta

## ADDED Requirements

### Requirement: Administrative request integrity

The provider SHALL require a token bound to the authenticated session on every state-changing administrative request and MUST reject a request whose token is missing, invalid, or bound to a different session.

#### Scenario: Missing token is rejected

- **WHEN** a state-changing administrative request arrives without a request token
- **THEN** the provider rejects the request and no state changes

#### Scenario: Token from another session is rejected

- **WHEN** a request carries a token issued for a different session
- **THEN** the provider rejects the request and no state changes

#### Scenario: Valid token proceeds

- **WHEN** a state-changing request carries the token bound to the caller's session
- **THEN** the provider performs the operation

### Requirement: Administrative response hardening

Administrative responses SHALL carry a content security policy that permits only same-origin scripts, styles, and form submissions, forbids framing, and a no-referrer policy.

#### Scenario: Security headers on console responses

- **WHEN** any administrative page is served
- **THEN** the response sets a same-origin content security policy, denies framing, and sets a no-referrer policy

#### Scenario: External and framed content are blocked

- **WHEN** console markup attempts to load an external origin, submit to an external origin, or be framed
- **THEN** the browser refuses it under the served policy
