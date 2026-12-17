# provider-control-plane Specification

## Purpose

Defines the provider server's local-first initialization, control-plane identity, outbound lighthouse tunnels, publish-only state and invite relay, networks, CAs, invitations, host inventory, lighthouse provisioning, audit, administration authentication, and API versioning.

## Requirements

### Requirement: Provider initialization

The provider SHALL initialize a stable provider identifier, administrator credentials, a master key, a control-plane key and certificate with a stable fingerprint, a database, and an administration endpoint bound to its configured address. The provider MUST NOT require a public inbound address.

#### Scenario: Initialization creates provider identity

- **WHEN** an administrator initializes a provider
- **THEN** the provider creates a stable identifier, admin credentials, master key, control-plane fingerprint, and database

#### Scenario: Provider starts behind NAT

- **WHEN** the provider starts without a public address
- **THEN** its administration listener binds the configured address (loopback by default) and connects outbound to any registered lighthouse

### Requirement: Control-plane identity pinning

The provider SHALL expose a stable control-plane fingerprint and public signing key in invites and state. An agent MUST verify cached state with the published signing key and confirm the provider fingerprint during enrollment; the host no longer uses a provider TLS pin.

#### Scenario: Fingerprint is published

- **WHEN** an administrator creates an invite
- **THEN** the invite contains the provider's control-plane fingerprint

#### Scenario: Signing key is published

- **WHEN** an administrator creates an invite
- **THEN** the invite contains the provider's control-plane public signing key

#### Scenario: Wrong provider is rejected

- **WHEN** a cached or enrollment response is not signed by the expected provider key
- **THEN** the agent rejects it

#### Scenario: Identity rotation is explicit

- **WHEN** an administrator rotates the control-plane identity
- **THEN** existing invites are invalidated and the new fingerprint and signing key must be distributed through a trusted channel

### Requirement: Network management

An administrator SHALL be able to create, list, and delete networks. A network MUST have dual-stack prefixes and a groups catalog. It MUST have at least one registered lighthouse before any invite is issued, and MUST NOT be deleted while active hosts exist.

#### Scenario: Create a network

- **WHEN** an administrator creates a network
- **THEN** the provider generates prefixes, a CA, and a groups catalog

#### Scenario: Delete is blocked

- **WHEN** an administrator attempts to delete a network with active hosts
- **THEN** the provider refuses and lists the dependent hosts

### Requirement: CA management

The provider SHALL create one CA per network, encrypt its private key, expose its fingerprint, support creating a successor, and support retiring a predecessor only when no live host certificate depends on it.

#### Scenario: CA fingerprint is visible

- **WHEN** an administrator views a network
- **THEN** the active CA fingerprint is displayed

#### Scenario: Successor rotation

- **WHEN** an administrator rotates a network CA
- **THEN** the provider creates a successor and includes both CAs in the trust bundle

### Requirement: Lighthouse registration

An administrator SHALL be able to claim a lighthouse for a network by presenting
its one-time claim code. The provider MUST connect outbound to the lighthouse,
authenticate the claim, establish a transfer tunnel, register a public transfer
endpoint, and record the lighthouse's instance ID, transfer endpoint, and public
Nebula underlay for that network. A valid claim SHALL complete without operator
confirmation unless the lighthouse requires approval.

#### Scenario: Claim a lighthouse

- **WHEN** an administrator runs the lighthouse claim command with a valid code
- **THEN** the provider connects to the lighthouse, establishes the tunnel, and
  records the binding's transfer endpoint and underlay

#### Scenario: Claim waits when approval is required

- **WHEN** the lighthouse requires approval for a claim
- **THEN** the provider waits for the operator's decision and records the binding
  only after approval

#### Scenario: Invalid or expired claim

- **WHEN** the claim code is invalid, expired, or already used
- **THEN** the provider refuses the claim and reports the reason

#### Scenario: Multiple lighthouses

- **WHEN** a provider registers more than one lighthouse
- **THEN** it records one transfer endpoint per lighthouse registration and
  advertises the list to agents

#### Scenario: Same lighthouse for a second network

- **WHEN** an administrator claims one lighthouse instance for another network
- **THEN** the provider records a second registration with its own transfer
  endpoint, underlay, certificate, and tunnel

#### Scenario: Duplicate network registration is refused

- **WHEN** a registration already exists for the same lighthouse instance and
  network
- **THEN** the provider refuses the duplicate claim without disturbing the
  existing registration

### Requirement: Outbound transfer tunnels

The provider SHALL connect outbound to each registered lighthouse binding and
MUST NOT require the lighthouse to connect inbound. It SHALL identify the
network when opening the tunnel, connect on demand, remain connected to the
designated binding while its invitation is pending, and reconnect to publish
state changes and renewals. The provider MUST NOT expose a device API listener.

#### Scenario: Provider reconnects after an address change

- **WHEN** the provider's public IP changes
- **THEN** it reconnects the outbound tunnel and the lighthouse restores the same
  public transfer port for that binding

#### Scenario: Lighthouse restarts

- **WHEN** a lighthouse restarts
- **THEN** the provider reconnects each binding and publishes its full per-host
  snapshot without changing the invite

#### Scenario: Provider is offline

- **WHEN** the provider is not connected to one binding
- **THEN** that binding's lighthouse serves cached state and refuses invitation
  enrollment until the provider reconnects

#### Scenario: Provider connects on demand

- **WHEN** an invite is created, a host state changes, or a renewal is due
- **THEN** the provider connects to the relevant lighthouse bindings and
  publishes the update

#### Scenario: Provider remains connected while an invite is pending

- **WHEN** an invitation is valid
- **THEN** the provider keeps an outbound tunnel to that invitation's designated
  binding so acceptance can be relayed

#### Scenario: One provider opens two tunnels to one lighthouse

- **WHEN** the provider has two networks registered on the same lighthouse
  instance
- **THEN** it opens one tunnel per network and identifies the network on each
  tunnel

#### Scenario: One tunnel failure is isolated

- **WHEN** one binding's tunnel fails
- **THEN** the provider keeps reconnecting it without stopping the other
  bindings' tunnels

### Requirement: Invitations

An administrator SHALL be able to create, list, and revoke invites. An invite MUST identify a network and exactly one designated lighthouse, and MUST carry only that transfer endpoint, the provider identifier, control-plane fingerprint and signing key, CA fingerprint, a fresh per-invite encryption public key, and a single-use token. It SHALL support an optional proposed host name and groups and MUST have a configurable expiry.

#### Scenario: Invite creation

- **WHEN** an administrator creates an invite
- **THEN** the provider returns a URL and token containing the designated transfer endpoint, fingerprints, and per-invite encryption key

#### Scenario: Invite targets one lighthouse

- **WHEN** an invite is created for a network with multiple lighthouses
- **THEN** the invite records exactly one designated lighthouse and carries only its transfer endpoint

#### Scenario: Invite carries a one-time encryption key

- **WHEN** an invite is created
- **THEN** the provider generates and stores a fresh encryption keypair for that invite

#### Scenario: Revoke unused invite

- **WHEN** an administrator revokes an unused invite
- **THEN** the token can no longer be redeemed and its key material is cleared

### Requirement: Invite hash publication

The provider SHALL publish each usable invite's token hash and expiry only to the invitation's designated lighthouse, and SHALL delete it there on revocation, expiry, or successful enrollment.

#### Scenario: Invite hash is published before use

- **WHEN** an invite becomes usable
- **THEN** the provider has published its token hash and expiry to the designated lighthouse

#### Scenario: Other lighthouses do not receive the hash

- **WHEN** an invite is created for a network with multiple lighthouses
- **THEN** only the designated lighthouse receives the token hash

#### Scenario: Revocation deletes the published hash

- **WHEN** an administrator revokes an unused invite
- **THEN** the provider deletes its hash from the designated lighthouse

#### Scenario: Successful enrollment deletes the published hash

- **WHEN** an invite is consumed
- **THEN** the provider removes its hash from the lighthouses and publishes the new host's initial state

### Requirement: Invite acceptance relay handling

The provider SHALL accept an invitation-relay stream from the invitation's designated lighthouse, decrypt the acceptance with the invite's one-time private key, validate the token and device keys, and return the initial encrypted host state or a typed rejection.

#### Scenario: Encrypted acceptance is decrypted

- **WHEN** the provider receives an invitation-relay stream from the designated lighthouse
- **THEN** it decrypts the payload with the invite's private key and validates the token and device identity

#### Scenario: Initial state is returned

- **WHEN** the invitation is valid
- **THEN** the provider returns the new host's encrypted initial state and publishes it to the lighthouses

#### Scenario: Rejection is returned without a host state

- **WHEN** the invitation or request is invalid
- **THEN** the provider returns a rejection and publishes no host state

#### Scenario: Private key is discarded

- **WHEN** the invitation is consumed, revoked, or expires
- **THEN** the provider deletes the per-invite private key

### Requirement: Host inventory

The provider SHALL list devices and hosts with their groups, overlay addresses, certificate expiry, last-seen time, applied revision, and status. Last-seen and applied revision SHALL come from lighthouse observations, not host health reports. An administrator SHALL be able to revoke a host and change its groups by reissuing its certificate.

#### Scenario: Group change reissues certificate

- **WHEN** an administrator changes a host's groups
- **THEN** the provider signs a new certificate with the new groups and publishes the updated state

#### Scenario: Revoke a host

- **WHEN** an administrator revokes a host
- **THEN** the provider marks it revoked, deletes its cached entry, and includes its fingerprint in the network blocklist

#### Scenario: Lighthouse observation updates host status

- **WHEN** the lighthouse reports a successful state fetch
- **THEN** the provider records the observed last-seen time and applied revision without receiving health details

### Requirement: Per-host encrypted state publication

The provider SHALL publish provider-signed, host-encrypted per-host state over each network lighthouse tunnel. It SHALL send revisioned deltas during a live session and a full per-host resync after every tunnel connection, and MUST NOT publish a merged network state or state history.

#### Scenario: Delta update is published

- **WHEN** one host's state changes during a live tunnel
- **THEN** the provider publishes that host's encrypted entry with a newer revision

#### Scenario: Network-wide change publishes every affected host

- **WHEN** the blocklist, CA bundle, lighthouse list, or endpoint list changes
- **THEN** the provider publishes updated entries for every host whose state changed

#### Scenario: Reconnect publishes a per-host resync

- **WHEN** the provider connects or reconnects to a lighthouse
- **THEN** it publishes the current per-host entries and the pending invites targeting that lighthouse so the cache converges

#### Scenario: Revocation deletes the host entry

- **WHEN** a host is revoked
- **THEN** the provider deletes its cached entry and publishes the updated blocklist to the other hosts

#### Scenario: Renewal is published without a host request

- **WHEN** a host certificate reaches the renewal threshold
- **THEN** the provider reissues it and publishes the updated encrypted entry

#### Scenario: No merged network state is published

- **WHEN** the provider publishes cache updates
- **THEN** it sends separate encrypted per-host blobs plus metadata and invite records, not one merged network state

### Requirement: Observed activity ingestion

The provider SHALL accept lighthouse observations containing a device key, host
ID, served revision, and observation time. It SHALL update last-seen and applied
revision from those observations and MUST NOT require or store host health
payloads.

#### Scenario: Observation updates last-seen

- **WHEN** the provider receives a host observation from a lighthouse
- **THEN** it records the observation time and served revision for that
  binding's network

#### Scenario: Observations batch while offline

- **WHEN** hosts fetch state while the provider is disconnected
- **THEN** the lighthouse retains the latest observations and delivers them on
  reconnect

#### Scenario: Observations are binding-scoped

- **WHEN** one provider has two network bindings on one lighthouse
- **THEN** observations arriving on one binding are applied only to that
  binding's network

#### Scenario: No health payload is accepted

- **WHEN** the provider processes lighthouse observations
- **THEN** it does not receive Nebula instance state, handshake details, or agent
  health reports

### Requirement: Lighthouse provisioning

The provider SHALL sign each claimed binding's Nebula certificate for its
selected network, assign its overlay addresses and groups, and send the CA
bundle, binding configuration, and blocklist over that binding's established
transfer tunnel. The lighthouse MUST validate the configuration before starting
that binding's Nebula process.

#### Scenario: Lighthouse receives its network identity

- **WHEN** a provider claims a lighthouse for a network
- **THEN** the provider signs the binding certificate and sends a configuration
  with the binding's assigned UDP port and lighthouse mode enabled

#### Scenario: Each network gets a separate configuration

- **WHEN** one lighthouse instance is registered for two networks
- **THEN** each binding receives its own certificate, CA bundle, overlay
  addresses, and Nebula configuration

#### Scenario: Invalid lighthouse configuration

- **WHEN** the provisioned configuration fails Nebula's config test on the
  lighthouse
- **THEN** the lighthouse refuses to start that binding's instance and reports
  the validation error to the provider

### Requirement: Audit

The provider SHALL record administrative logins, network changes, CA operations, invite creation and redemption, enrollments, renewals, revocations, and lighthouse claims with actor, time, and target. Audit records MUST NOT contain private keys.

#### Scenario: Enrollment is audited

- **WHEN** a device enrolls
- **THEN** an audit entry records the device, network, invite, time, and result

#### Scenario: Lighthouse claim is audited

- **WHEN** a lighthouse is claimed
- **THEN** an audit entry records the provider, lighthouse identity, transfer endpoint, and result

#### Scenario: No private keys in audit

- **WHEN** an audit record is written
- **THEN** it contains no private key material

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

### Requirement: API versioning

The provider SHALL expose an API version in invites, state, and transfer endpoint responses. It MUST reject an incompatible agent with an actionable error that identifies the supported version.

#### Scenario: Incompatible agent is rejected

- **WHEN** an agent using an unsupported API version enrolls or polls
- **THEN** the provider returns an error naming the supported version

### Requirement: Lighthouse registration identity

The provider SHALL store a local registration identifier and the lighthouse's
stable instance identifier for each claimed network. It MUST use the local
identifier for its own records and tunnel management, and the instance identifier
in transfer endpoints, host state, and host-authentication audiences.

#### Scenario: Two registrations share an instance ID

- **WHEN** one lighthouse instance is registered for two networks
- **THEN** both registrations store the same instance identifier and distinct
  local identifiers

#### Scenario: Wire identity is the instance ID

- **WHEN** the provider advertises a transfer endpoint or builds host state
- **THEN** it uses the lighthouse instance identifier, not the local registration
  identifier

#### Scenario: Local identity is unique

- **WHEN** the provider stores multiple lighthouse registrations
- **THEN** each registration's local identifier is unique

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

### Requirement: Administrative response hardening

Administrative responses SHALL carry a content security policy that permits only same-origin scripts, styles, and form submissions, forbids framing, and a no-referrer policy.

#### Scenario: Security headers on console responses

- **WHEN** any administrative page is served
- **THEN** the response sets a same-origin content security policy, denies framing, and sets a no-referrer policy

#### Scenario: External and framed content are blocked

- **WHEN** console markup attempts to load an external origin, submit to an external origin, or be framed
- **THEN** the browser refuses it under the served policy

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
