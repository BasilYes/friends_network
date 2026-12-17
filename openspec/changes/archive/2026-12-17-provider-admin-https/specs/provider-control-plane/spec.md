# Spec Delta

## ADDED Requirements

### Requirement: Administration listener HTTPS default

The provider SHALL serve its administration listener over HTTPS using an auto-generated self-signed certificate by default, including when a configuration omits a transport setting. An administrator SHALL be able to disable HTTPS explicitly in configuration and switch transport modes by restarting the provider. HTTPS MUST be the default for both new and existing provider configurations.

#### Scenario: Default and legacy configuration serve HTTPS

- **WHEN** the provider starts with HTTPS not explicitly disabled, including a configuration that predates the transport setting
- **THEN** the administration listener accepts HTTPS with a self-signed certificate

#### Scenario: Explicit opt-out serves HTTP

- **WHEN** the provider configuration explicitly disables HTTPS
- **THEN** the administration listener serves plain HTTP subject to the plaintext boundary

#### Scenario: Mode switch takes effect on restart

- **WHEN** an administrator changes the transport setting in configuration and restarts the provider
- **THEN** the administration listener serves the newly configured transport without reinitializing the provider

### Requirement: Self-signed administration certificate

With HTTPS enabled, the provider SHALL generate, store encrypted with the master key, and reuse a self-signed administration certificate. The certificate SHALL cover loopback names, the host identity, the literal bind address when specific, and configured extra names and IPs. It SHALL be regenerated when missing, expired, or when the configured SAN set changes, and its fingerprint SHALL be printed at startup.

#### Scenario: First TLS startup generates and stores the certificate

- **WHEN** the provider starts with HTTPS enabled and no stored administration certificate exists
- **THEN** it generates a self-signed certificate and private key, stores the key encrypted with the master key, starts TLS, and prints the certificate fingerprint

#### Scenario: Auto-generated SANs cover local access

- **WHEN** no extra admin certificate hosts are configured
- **THEN** the certificate SANs include loopback names and addresses, the host name, and the literal bind address when one is specified

#### Scenario: Configured hosts are added to SANs

- **WHEN** the configuration lists additional DNS names or IP addresses for the admin certificate
- **THEN** the generated certificate SANs include those names or addresses in addition to the automatic set

#### Scenario: Stale certificate is regenerated

- **WHEN** the provider starts with HTTPS enabled and the stored certificate is missing, expired, or does not cover the configured SAN set
- **THEN** it regenerates the certificate before serving and prints the new fingerprint

#### Scenario: Backup preserves the certificate

- **WHEN** a provider backup is restored and started with unchanged transport configuration
- **THEN** the restored provider reuses the backed-up administration certificate and fingerprint

### Requirement: Plaintext administration boundary

When HTTPS is disabled, the provider SHALL allow plain HTTP on a loopback administration address and SHALL allow a non-loopback address only when `admin_public_url` is an `https://` URL; otherwise it MUST refuse to start. When set, `admin_public_url` SHALL always be an `https://` origin and SHALL designate the console's external origin.

#### Scenario: Loopback plaintext is allowed

- **WHEN** HTTPS is explicitly disabled and the administration address is loopback
- **THEN** the provider serves plain HTTP on that loopback address

#### Scenario: Non-loopback plaintext without public URL is refused

- **WHEN** HTTPS is explicitly disabled and the administration address is not loopback and `admin_public_url` is unset
- **THEN** the provider refuses to start and reports that non-loopback plaintext requires an HTTPS public URL

#### Scenario: Non-loopback plaintext behind a TLS proxy is allowed

- **WHEN** HTTPS is disabled, the administration address is a non-loopback interface such as a VPN address, and `admin_public_url` is an `https://` URL
- **THEN** the provider starts the plaintext listener for the TLS-terminating reverse proxy

#### Scenario: Non-HTTPS public URL is rejected

- **WHEN** `admin_public_url` is set to a value that is not an `https://` origin
- **THEN** the provider refuses to start

### Requirement: Administrative transport hardening

When the effective console connection is HTTPS — because provider TLS is enabled or `admin_public_url` is an `https://` origin — administrative responses SHALL set Strict-Transport-Security and session cookies SHALL carry Secure. Loopback plain HTTP without an HTTPS public URL MUST NOT require Secure cookies.

#### Scenario: Direct HTTPS hardens responses and cookies

- **WHEN** the console is served over provider TLS
- **THEN** responses include Strict-Transport-Security and the session cookie is marked Secure

#### Scenario: HTTPS reverse proxy hardens responses and cookies

- **WHEN** the provider serves plain HTTP behind an `https://` `admin_public_url`
- **THEN** responses include Strict-Transport-Security and the session cookie is marked Secure

#### Scenario: Local plaintext does not require Secure cookies

- **WHEN** the console is served over loopback plain HTTP with no HTTPS public URL
- **THEN** session cookies are not marked Secure and no Strict-Transport-Security header is sent

## MODIFIED Requirements

### Requirement: Provider initialization

The provider SHALL initialize a stable provider identifier, administrator credentials, a master key, a control-plane key and certificate with a stable fingerprint, a database, and an administration endpoint bound to its configured address. The provider MUST NOT require a public inbound address.

#### Scenario: Initialization creates provider identity

- **WHEN** an administrator initializes a provider
- **THEN** the provider creates a stable identifier, admin credentials, master key, control-plane fingerprint, and database

#### Scenario: Provider starts behind NAT

- **WHEN** the provider starts without a public address
- **THEN** its administration listener binds the configured address (loopback by default) and connects outbound to any registered lighthouse

### Requirement: Authentication and rate limiting

The administration UI and API SHALL be reachable only on the configured administration listener, require authentication, support session revocation, and rate-limit login. The provider MUST NOT expose a device API or offer public self-registration. Lighthouse tunnels SHALL authenticate the provider control-plane certificate, and invitation admission SHALL be rate-limited at the lighthouse.

#### Scenario: Unauthenticated access is rejected

- **WHEN** a request reaches an administrative endpoint without a valid session or API key
- **THEN** the provider rejects it

#### Scenario: Admin UI is not exposed through transfer

- **WHEN** an agent or attacker connects to the public transfer endpoint
- **THEN** no administrative path is reachable there

#### Scenario: Enrollment rate limit

- **WHEN** invitation admission attempts exceed the configured rate
- **THEN** the lighthouse rejects further attempts temporarily

#### Scenario: Provider has no device listener

- **WHEN** the provider is running
- **THEN** it does not listen for host device connections

### Requirement: Administrative request origin validation

State-changing administrative requests SHALL reject a present `Origin` naming any origin other than the effective console origin — the configured `admin_public_url` when set, otherwise the effective scheme and request host. Because administrative responses mandate a no-referrer policy, an opaque `Origin: null` SHALL proceed only when Fetch Metadata reports `Sec-Fetch-Site: same-origin`; a missing or different `Sec-Fetch-Site` MUST be rejected. Requests without an `Origin` header MAY proceed.

#### Scenario: Foreign origin is rejected

- **WHEN** a state-changing administrative request carries an `Origin` naming another origin
- **THEN** the provider rejects it with no state change

#### Scenario: Matching origin proceeds

- **WHEN** a state-changing administrative request carries an `Origin` matching the effective console origin
- **THEN** the origin check passes and the remaining request checks apply

#### Scenario: HTTPS reverse proxy origin proceeds

- **WHEN** `admin_public_url` is an `https://` origin and a state-changing request carries that origin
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
