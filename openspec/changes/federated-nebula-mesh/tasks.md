# Tasks

## 1. Foundation and contracts

- [x] 1.1 Initialize the Go module and the `fnd`, `fn`, and `fnl` binaries with a shared version command; verify `go build ./...` succeeds and all three binaries print a version.
- [x] 1.2 Define API v1 wire types for invites, transfer endpoints, control-plane pins, enrollment, lighthouse claims, tunnel messages, memberships, state, health, and errors; verify JSON round-trip tests pass and unknown fields are rejected.
- [x] 1.3 Define agent-local config types for providers, transfer endpoints, memberships, exposure, and guardrails; verify load/validate tests cover defaults, missing files, and invalid values.
- [x] 1.4 Create SQLite migrations for providers, networks, CAs, devices, hosts, lighthouses, transfer endpoints, invites, and audit; verify up/down migrations and uniqueness constraints with tests.
- [x] 1.5 Implement canonical request signing shared by server and agent with the provider ID as the audience; verify test vectors pass, cross-provider replay fails, and changing a transfer endpoint does not invalidate a signature.
- [x] 1.6 Document the API v1 contract, transfer endpoint format, and local config schema under `docs/`; verify every documented example parses in a test.

## 2. Provider core: identity, networks, invites, enrollment

- [x] 2.1 Implement `fnd init` to create a stable provider ID, admin credentials (password plus TOTP), master-key loading, control-plane key and self-signed certificate with a stable fingerprint, database, and config; verify a clean-directory init and loopback-only binding with no public inbound requirement.
- [x] 2.2 Implement per-network CA creation with encrypted private key, fingerprint, and expiry; verify the CA certificate parses, the stored key is encrypted, and the fingerprint matches the certificate.
- [x] 2.3 Implement network creation with random dual-stack prefixes, groups catalog, and lighthouse association; verify prefix uniqueness across many creations, generated host certs use v2, and invites are refused until a lighthouse is registered.
- [x] 2.4 Implement invite creation with transfer endpoint list, provider ID, control-plane fingerprint, CA fingerprint, hashing, expiry, listing, and revocation; verify a token is single-use, expired tokens fail, an unused revoked token cannot be redeemed, and creation is refused when the network has no registered lighthouse.
- [x] 2.5 Implement the enrollment endpoint reachable through a transfer stream: validate token, deduplicate by device public key, allocate addresses, sign the host certificate, and return state; verify an integration test enrolls a device through a fake transfer endpoint.
- [x] 2.6 Implement device authentication middleware for Ed25519 signatures with provider ID, method, path, body hash, and timestamp checks; verify valid requests pass and cross-provider replay and stale timestamps fail.
- [x] 2.7 Implement the revisioned state endpoint returning memberships, certificates, CA bundle, blocklist, lighthouses, transfer endpoints, groups, provider control-plane fingerprint, and revision; verify a state fetch matches the enrolled host and increments on changes.
- [x] 2.8 Implement API version advertisement and incompatible-agent rejection; verify an old-version client receives an actionable error naming the supported version.
- [x] 2.9 Document the provider API and enrollment flow through a lighthouse; verify the documented examples against a local test server.

## 3. Provider transfer and lighthouse registration

- [x] 3.1 Implement the provider tunnel client: mutual TLS to a lighthouse using the provider control-plane certificate, HTTP/2 CONNECT stream handling, and dialing the loopback device API; verify a stream reaches the device API through a test lighthouse.
- [x] 3.2 Implement `fnd lighthouse claim` to select a network, parse the claim URL and TLS pin, connect outbound, authenticate the provider, submit the one-time code, receive the transfer endpoint and public Nebula underlay, and wait for operator confirmation; verify success, rejection, expired-code, and missing-network paths.
- [x] 3.3 Persist lighthouse registrations, transfer endpoints, and public Nebula underlays, reconnect after provider address changes and lighthouse restarts, and expose status; verify the transfer endpoint and port remain stable across reconnects.
- [x] 3.4 Provision the lighthouse over the tunnel: assign overlay addresses and groups, sign its Nebula certificate, send the CA bundle, blocklist, and typed lighthouse configuration, and record readiness; verify the lighthouse receives and validates the configuration.
- [x] 3.5 Implement lighthouse revocation and removal, closing the transfer endpoint and stopping the lighthouse Nebula instance; verify the provider stops advertising the endpoint.
- [x] 3.6 Add provider CLI/UI lighthouse management (claim, list, status, revoke, transfer endpoint); verify each operation and document the claim flow.

## 4. Lighthouse node (`fnl`)

- [x] 4.1 Implement `fnl init` to generate the lighthouse identity keypair, Nebula keypair, single-use time-limited claim code, self-signed claim TLS certificate and pin, public claim listener, public Nebula underlay and UDP port, and persisted instance state; verify the claim URL is printed and the code is stored only as a hash.
- [x] 4.2 Implement the claim endpoint with provider mutual-TLS authentication, code validation, provider identity display, and operator confirmation; verify an approved claim binds the provider and a rejected or expired claim does not.
- [x] 4.3 Implement the tunnel server with provider authentication, HTTP/2 CONNECT streams, transfer port allocation from the configured range, persistence, and connection/rate limits; verify port conflicts are refused and mappings survive restarts.
- [x] 4.4 Implement the public transfer listener per provider: accept a device TCP connection, open a provider tunnel stream, pipe bytes in both directions, and close cleanly when the provider is offline; verify an end-to-end TLS session reaches the provider.
- [x] 4.5 Implement Nebula provisioning and validation: receive the signed certificate, CA bundle, blocklist, and configuration, run `nebula -test`, write the files atomically, start the lighthouse instance, report health, and enforce default-deny with no provider-supplied exposure rules; verify an invalid config or inbound service rule leaves the previous state intact.
- [x] 4.6 Handle lighthouse certificate renewal and configuration updates over the tunnel with the same hot-reload and restart rules as a host; verify a renewal does not require a new claim code.
- [x] 4.7 Implement reconnect persistence, revocation, and multiple `fnl` instances per host with distinct keys, transfer ports, and Nebula UDP ports; verify one instance failing does not affect another.
- [x] 4.8 Add the `fnl` systemd unit and Compose service, port-range configuration, public firewall guidance, and operator documentation; verify a clean public host initializes, claims, and serves a transfer endpoint.

## 5. Certificate lifecycle

- [x] 5.1 Implement the host renewal scheduler at 50 percent remaining with the same public key, skewed `NotBefore`, and `NotAfter` capped by the CA; verify unit tests cover renewal, no-early-renewal, and renewal through a transfer endpoint.
- [x] 5.2 Implement reissuance for an expired host certificate using a valid device API key; verify an expired-host integration test recovers without a new invite.
- [x] 5.3 Implement revocation by fingerprint and per-membership blocklist generation; verify a revoked host appears only in its network's blocklist and peers reject it.
- [x] 5.4 Implement staged CA rotation: successor creation, old-plus-new trust bundle, renewed certs signed by the successor, and retirement blocked while live old-CA certificates exist; verify with an integration test.
- [x] 5.5 Implement expiry visibility and configurable warnings in the provider CLI/UI; verify a host in the warning window shows the warning and the host/expiry values.
- [x] 5.6 Verify CA key protection and signing refusal after expiry; test that a database-only copy cannot decrypt the CA and an expired CA rejects new signatures.
- [x] 5.7 Implement lighthouse certificate renewal delivery and application over the tunnel; verify a renewal succeeds without a new claim and a rejected configuration keeps the last known good state.
- [x] 5.8 Document rotation, revocation, expiry recovery, and lighthouse renewal for operators; verify the documented commands run against a local provider and `fnl` instance.

## 6. Agent core and reconciliation

- [x] 6.1 Implement agent key generation and storage for one Ed25519 device key and per-membership Nebula keys; verify file modes are `0600` and keys are never sent to the provider.
- [x] 6.2 Implement the signed provider client with a provider-ID audience; verify it passes the provider's auth middleware and fails cross-provider, stale, and replayed requests.
- [x] 6.3 Implement transfer endpoint connection with control-plane pin verification and ordered failover; verify a wrong pin, an offline first endpoint, and an offline provider are reported correctly.
- [x] 6.4 Implement state polling and revision handling; verify an older revision is ignored and a newer valid revision is applied and recorded.
- [x] 6.5 Implement membership and local-route conflict detection with IPv4/IPv6 overlap logic; verify fixture route tables cover membership-to-membership, home-LAN, duplicate-prefix, and that a transfer endpoint adds no overlay route.
- [x] 6.6 Implement the config renderer from provider state plus local fields and exposure, including lighthouse static maps and transfer endpoint metadata; verify golden tests cover dual-stack, IPv6-only, lighthouse, and two-membership outputs.
- [x] 6.7 Implement atomic apply: stage files, run Nebula's config test, swap, reload or restart, health-check, and roll back; verify a bad config keeps the old files and a good config applies.
- [x] 6.8 Implement the systemd instance manager with a template unit, local `fnN` TUN allocation, dynamic client port, and fixed lighthouse port; verify two memberships produce two units and both start.
- [x] 6.9 Implement health reporting and acknowledgement, including the transfer endpoint in use; verify the provider records revision, certificate fingerprint/expiry, last handshake, agent version, endpoint, and last-seen time.
- [x] 6.10 Implement offline tolerance and backoff across all endpoints; verify a provider outage keeps the instance running and recovery resumes polling without deleting state.
- [x] 6.11 Implement `fn leave` for one membership; verify only that instance and its state are removed and other memberships keep running.
- [x] 6.12 Document agent paths, state, key custody, transfer endpoint behavior, and reconciliation; verify the documented layout matches a test install.

## 7. Device exposure

- [x] 7.1 Implement the `expose.yaml` loader and `fn expose add|ls|rm` CLI; verify edits round-trip and the file remains the source of truth.
- [x] 7.2 Implement exposure validation against the provider group catalog, known hosts, and local allowed/denied port lists; verify unknown groups, unknown hosts, and denied ports are rejected with clear errors.
- [x] 7.3 Implement the firewall renderer for the default-deny baseline plus group and host rules; verify golden tests show SSH only on network A and Grafana only on network B.
- [x] 7.4 Implement guardrails that reject provider-supplied firewall, paths, TUN, listen port, DNS, unsafe routes, and hooks; verify a malicious state is rejected and no partial config is applied.
- [x] 7.5 Implement effective-policy reporting for the owner and membership-scoped reporting for each provider; verify a provider cannot see another membership's rules.
- [x] 7.6 Document exposure syntax, group/host semantics, and guardrails; verify the documented examples render in tests.

## 8. Enrollment UX and client CLI

- [x] 8.1 Implement invite parsing from the URL fragment with transfer endpoint list, provider ID, control-plane fingerprint, CA fingerprint, and token; verify malformed, expired, and mismatched-fingerprint invites fail before network use.
- [x] 8.2 Implement interactive and non-interactive `fn join`; verify interactive confirmation and non-interactive expected-fingerprint enforcement.
- [x] 8.3 Implement enrollment request construction and transfer endpoint failover with public keys, device metadata, existing prefixes, and local conflict routes; verify the provider returns a valid cert and state.
- [x] 8.4 Implement `fn status`, `fn provider ls`, and `fn leave`; verify status lists every membership, provider, transfer endpoint, addresses, expiry, instance state, and effective exposure.
- [x] 8.5 Add the agent systemd unit, install script, and deb/rpm/static packaging; verify installation on a clean Linux container and a successful first enrollment through a lighthouse.
- [x] 8.6 Write the friend quickstart: install, `fn join`, status, expose, leave; verify every command in the quickstart works end to end.

## 9. Provider administration

- [x] 9.1 Implement admin authentication with password plus TOTP, server-side sessions, session revocation, and login/enrollment rate limits; verify unauthenticated access is rejected and rate limits trigger.
- [x] 9.2 Implement network, invite, and host pages plus CLI parity; verify create, list, inspect, revoke, and invite-revoke flows through both surfaces.
- [x] 9.3 Implement the CA rotation and retirement UI/CLI with dependent-host reporting; verify rotation shows both CAs and retirement is blocked while old certs are live.
- [x] 9.4 Implement lighthouse management pages plus CLI parity for claim, transfer endpoint, readiness, reconnect status, and revocation; verify the operator flow end to end.
- [x] 9.5 Implement the audit log for logins, networks, CAs, invites, enrollments, renewals, revocations, and lighthouse claims; verify entries include actor, time, target, and no private key material.
- [x] 9.6 Implement provider-side API version handling and actionable incompatibility errors; verify an unsupported agent gets a clear error in the UI and logs.
- [x] 9.7 Document provider administration, authentication, lighthouse management, and audit; verify the documented admin flows against a local provider and confirm the admin UI is unreachable through the transfer port.

## 10. Deployment and packaging

- [x] 10.1 Create the private-provider deployment: `fnd` plus systemd, loopback admin/device API, outbound lighthouse tunnels, no public TLS or Caddy requirement; verify it runs behind NAT and serves a device through a lighthouse.
- [x] 10.2 Create the public lighthouse deployment: `fnl` plus systemd or Compose, claim port, transfer TCP range, Nebula UDP port, and public firewall guidance; verify a clean public host initializes and accepts a provider claim.
- [x] 10.3 Implement provider backup and restore for the SQLite database, master key, and control-plane key; verify a restore on a clean host preserves networks, CAs, host inventory, and lighthouse registrations.
- [x] 10.4 Add release packaging and checksums for `fnd`, `fn`, and `fnl`; verify the artifacts install and report the expected version.
- [x] 10.5 Document provider-at-home deployment, lighthouse hosting, port ranges, backup, and upgrade/rollback; verify the documented quickstarts work on a clean provider host and a clean public lighthouse.
- [x] 10.6 Document multi-provider lighthouse sharing, capacity, and operator revocation; verify two providers can share one lighthouse host on distinct ports.

## 11. Integration acceptance

- [x] 11.1 Run the private-provider acceptance test: `fnd` behind NAT claims a public lighthouse, a device enrolls through the transfer endpoint, state and renewal work, and existing Nebula tunnels survive the provider going offline; verify all stages.
- [x] 11.2 Run the reverse lighthouse enrollment test: `fnl init`, provider claim, operator confirmation, Nebula provisioning, provider reconnect, lighthouse restart, and revocation; verify no new claim code is needed after enrollment.
- [x] 11.3 Run the two-provider acceptance test: one device joins two independent providers with different lighthouses, exposes different services on each, renews one membership, revokes the other, and survives one provider outage; verify isolation.
- [x] 11.4 Run transfer security tests: a pin mismatch is rejected, the lighthouse cannot read enrollment tokens or state, the admin UI is unreachable through the transfer port, and claim codes cannot be reused or used after expiry.
- [x] 11.5 Run multi-lighthouse and mobility tests: provider IP change, first-endpoint failure, lighthouse restart, port mapping persistence, and endpoint list updates from state; verify no invite regeneration is needed.
- [x] 11.6 Run a 10-host smoke test across two networks and two lighthouses; verify enrollment, discovery, renewal, status, and revocation complete without manual provider intervention.
- [x] 11.7 Run the friend quickstart command paths locally with only the published docs and temporary directories; verify no undocumented steps are required (manual fresh-hardware acceptance remains a deployment sign-off).
- [x] 11.8 Complete the release checklist: versions pinned, API version documented, migrations tested, backups verified, claim and transfer limits tested, and known limitations listed.

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived specs and tasks reflect the implemented behavior.
