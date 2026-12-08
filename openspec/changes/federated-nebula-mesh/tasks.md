# Tasks

## 1. Foundation and contracts

- [ ] 1.1 Initialize the Go module and the `fnd` and `fn` binaries with a shared version command; verify `go build ./...` succeeds and both binaries print a version.
- [ ] 1.2 Define API v1 wire types for invites, enrollment, memberships, lighthouses, state, health, and errors; verify JSON round-trip tests pass and unknown fields are rejected.
- [ ] 1.3 Define agent-local config types for providers, memberships, exposure, and guardrails; verify load/validate tests cover defaults, missing files, and invalid values.
- [ ] 1.4 Create SQLite migrations for networks, CAs, devices, hosts, invites, and audit; verify up/down migrations and uniqueness constraints with tests.
- [ ] 1.5 Implement canonical request signing shared by server and agent; verify test vectors pass and a signature made for one origin is rejected by another.
- [ ] 1.6 Document the API v1 contract and local config schema under `docs/`; verify every documented example parses in a test.

## 2. Provider core: identity, networks, invites, enrollment

- [ ] 2.1 Implement `fnd init` to create a stable provider ID, admin credentials (password plus TOTP), master-key loading, database, and config; verify a clean-directory init and refusal to bind a public address without TLS.
- [ ] 2.2 Implement per-network CA creation with encrypted private key, fingerprint, and expiry; verify the CA certificate parses, the stored key is encrypted, and the fingerprint matches the certificate.
- [ ] 2.3 Implement network creation with random dual-stack prefixes, groups catalog, and lighthouse endpoint; verify prefix uniqueness across many creations and that generated host certs use v2.
- [ ] 2.4 Implement invite creation, hashing, expiry, listing, and revocation; verify a token is single-use, an expired token is rejected, and an unused revoked token cannot be redeemed.
- [ ] 2.5 Implement the enrollment endpoint: validate token, deduplicate by device public key, allocate addresses, sign the host certificate, and return state; verify an integration test enrolls a device and inspects the returned certificate.
- [ ] 2.6 Implement device authentication middleware for Ed25519 signatures with audience, method, path, body hash, and timestamp checks; verify valid requests pass and cross-provider replay and stale timestamps fail.
- [ ] 2.7 Implement the revisioned state endpoint returning memberships, certificates, CA bundle, blocklist, lighthouses, groups, and revision; verify a state fetch matches the enrolled host and increments on changes.
- [ ] 2.8 Implement API version advertisement and incompatible-agent rejection; verify an old-version client receives an actionable error naming the supported version.
- [ ] 2.9 Document the provider API and enrollment flow; verify the documented `curl` examples against a local test server.

## 3. Certificate lifecycle

- [ ] 3.1 Implement the host renewal scheduler at 50 percent remaining with the same public key, skewed `NotBefore`, and `NotAfter` capped by the CA; verify unit tests cover renewal and no-early-renewal cases.
- [ ] 3.2 Implement reissuance for an expired host certificate using a valid device API key; verify an expired-host integration test recovers without a new invite.
- [ ] 3.3 Implement revocation by fingerprint and per-membership blocklist generation; verify a revoked host appears only in its network's blocklist and peers reject it.
- [ ] 3.4 Implement staged CA rotation: successor creation, old-plus-new trust bundle, renewed certs signed by the successor, and retirement blocked while live old-CA certificates exist; verify with an integration test.
- [ ] 3.5 Implement expiry visibility and configurable warnings in the provider CLI/UI; verify a host in the warning window shows the warning and the host/expiry values.
- [ ] 3.6 Verify CA key protection and signing refusal after expiry; test that a database-only copy cannot decrypt the CA and an expired CA rejects new signatures.
- [ ] 3.7 Document rotation, revocation, and expiry recovery for operators; verify the documented commands run against a local provider.

## 4. Agent core and reconciliation

- [ ] 4.1 Implement agent key generation and storage for one Ed25519 device key and per-membership Nebula keys; verify file modes are `0600` and keys are never sent to the provider.
- [ ] 4.2 Implement the signed provider client; verify it passes the provider's auth middleware and fails cross-provider and stale requests.
- [ ] 4.3 Implement state polling and revision handling; verify an older revision is ignored and a newer valid revision is applied and recorded.
- [ ] 4.4 Implement membership and local-route conflict detection with IPv4/IPv6 overlap logic; verify fixture route tables cover membership-to-membership, home-LAN, and duplicate-prefix cases.
- [ ] 4.5 Implement the config renderer from provider state plus local fields and exposure; verify golden tests cover dual-stack, IPv6-only, lighthouse, and two-membership outputs.
- [ ] 4.6 Implement atomic apply: stage files, run Nebula's config test, swap, reload or restart, health-check, and roll back; verify a bad config keeps the old files and a good config applies.
- [ ] 4.7 Implement the systemd instance manager with a template unit, local `fnN` TUN allocation, dynamic client port, and fixed lighthouse port; verify two memberships produce two units and both start.
- [ ] 4.8 Implement health reporting and acknowledgement; verify the provider records revision, certificate fingerprint/expiry, last handshake, agent version, and last-seen time.
- [ ] 4.9 Implement offline tolerance and backoff; verify a provider outage keeps the instance running and recovery resumes polling without deleting state.
- [ ] 4.10 Implement `fn leave` for one membership; verify only that instance and its state are removed and other memberships keep running.
- [ ] 4.11 Document agent paths, state, key custody, and reconciliation; verify the documented layout matches a test install.

## 5. Device exposure

- [ ] 5.1 Implement the `expose.yaml` loader and `fn expose add|ls|rm` CLI; verify edits round-trip and the file remains the source of truth.
- [ ] 5.2 Implement exposure validation against the provider group catalog, known hosts, and local allowed/denied port lists; verify unknown groups, unknown hosts, and denied ports are rejected with clear errors.
- [ ] 5.3 Implement the firewall renderer for the default-deny baseline plus group and host rules; verify golden tests show SSH only on network A and Grafana only on network B.
- [ ] 5.4 Implement guardrails that reject provider-supplied firewall, paths, TUN, listen port, DNS, unsafe routes, and hooks; verify a malicious state is rejected and no partial config is applied.
- [ ] 5.5 Implement effective-policy reporting for the owner and membership-scoped reporting for each provider; verify a provider cannot see another membership's rules.
- [ ] 5.6 Document exposure syntax, group/host semantics, and guardrails; verify the documented examples render in tests.

## 6. Enrollment UX and client CLI

- [ ] 6.1 Implement invite parsing from the URL fragment with provider ID, CA fingerprint, and token; verify malformed, expired, and mismatched-fingerprint invites fail before network use.
- [ ] 6.2 Implement interactive and non-interactive `fn join`; verify interactive confirmation and non-interactive expected-fingerprint enforcement.
- [ ] 6.3 Implement enrollment request construction with public keys, device metadata, existing prefixes, and local conflict routes; verify the provider returns a valid cert and state.
- [ ] 6.4 Implement `fn status`, `fn provider ls`, and `fn leave`; verify status lists every membership, provider, addresses, expiry, instance state, and effective exposure.
- [ ] 6.5 Add the agent systemd unit, install script, and deb/rpm/static packaging; verify installation on a clean Linux container and a successful first enrollment.
- [ ] 6.6 Write the friend quickstart: install, `fn join`, status, expose, leave; verify every command in the quickstart works end to end.

## 7. Provider administration

- [ ] 7.1 Implement admin authentication with password plus TOTP, server-side sessions, session revocation, and login/enrollment rate limits; verify unauthenticated access is rejected and rate limits trigger.
- [ ] 7.2 Implement network, invite, and host pages plus CLI parity; verify create, list, inspect, revoke, and invite-revoke flows through both surfaces.
- [ ] 7.3 Implement the CA rotation and retirement UI/CLI with dependent-host reporting; verify rotation shows both CAs and retirement is blocked while old certs are live.
- [ ] 7.4 Implement the audit log for logins, networks, CAs, invites, enrollments, renewals, and revocations; verify entries include actor, time, target, and no private key material.
- [ ] 7.5 Implement provider-side API version handling and actionable incompatibility errors; verify an unsupported agent gets a clear error in the UI and logs.
- [ ] 7.6 Document provider administration, authentication, and audit; verify the documented admin flows against a local provider.

## 8. Deployment and lighthouse

- [ ] 8.1 Create the Docker Compose stack for `fnd` plus Caddy with TLS and loopback-only `fnd` binding; verify HTTPS boot, certificate issuance, and cleartext public-bind refusal.
- [ ] 8.2 Implement lighthouse config and certificate generation per network, plus a Compose service with a fixed UDP port, `am_lighthouse`, and `tun.disabled`; verify `nebula -test` passes and two hosts discover each other.
- [ ] 8.3 Implement provider backup and restore for the SQLite database plus master key; verify a restore on a clean host preserves networks, CAs, and host inventory.
- [ ] 8.4 Add the single-binary plus systemd deployment path; verify a clean VM can initialize, create a network, and serve HTTPS behind a reverse proxy.
- [ ] 8.5 Add release packaging and checksums for `fnd` and `fn`; verify the artifacts install and report the expected version.
- [ ] 8.6 Document provider deployment, lighthouse hosting, backup, and upgrade/rollback; verify the documented Compose quickstart works on a clean VPS.

## 9. Integration acceptance

- [ ] 9.1 Run the two-provider acceptance test: one device joins two independent providers, exposes different services on each, renews one membership, revokes the other, and survives one provider outage; verify all seven scenarios from `design.md`.
- [ ] 9.2 Run security integration tests: malicious provider state is rejected, cross-provider request replay fails, a database-only leak does not expose CA keys, and an expired host certificate recovers with its API key.
- [ ] 9.3 Run a 10-host smoke test across two networks; verify enrollment, discovery, renewal, status, and revocation complete without manual provider intervention.
- [ ] 9.4 Perform a friend quickstart dry run on a clean Linux machine with only the published docs; verify no undocumented steps are required.
- [ ] 9.5 Complete the release checklist: versions pinned, API version documented, migrations tested, backups verified, and known limitations listed.

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived specs and tasks reflect the implemented behavior.
