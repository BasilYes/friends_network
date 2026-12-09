# Integration test catalog

This catalog lists the integration tests required to cover the full product
behavior described by the OpenSpec change `federated-nebula-mesh`
(`openspec/changes/federated-nebula-mesh/specs/`). It is both a plan and a
coverage map: every case has an ID, the spec scenario it exercises, an
automation tier, and the current status.

The catalog is intentionally end-to-end. Unit and golden tests remain the
first line of defense; the cases here cross at least two boundaries
(CLI ↔ provider ↔ tunnel ↔ lighthouse ↔ agent ↔ Nebula config/systemd).

## Status legend

| Mark | Meaning |
|---|---|
| ✅ | Automated today; the covering test is named. |
| 🟡 | Partial: a unit/component test covers the logic, but no test crosses the full path. |
| ⬜ | No integration test yet. |

## Automation tiers

| Tier | Meaning | Where it runs |
|---|---|---|
| `I` | In-process Go integration: real provider, real lighthouse, real transfer listener, real agent; Nebula/systemd commands stubbed. | `go test ./internal/integration -count=1` |
| `C` | CLI black-box: builds `fnd`/`fn`/`fnl`, runs them in temporary directories with real loopback listeners. | `scripts/smoke.sh` and new `scripts/integration-*.sh` |
| `D` | Multi-container Docker: one container per machine, all network traffic on a private compose bridge, no host ports. | `make test-e2e-docker` / `scripts/docker-e2e.sh` |
| `H` | Host/privileged: real systemd units, TUN devices, Nebula binaries, real UDP peer discovery and handshakes. | Dedicated Linux VM/container, never the default test run |

Existing harness: `internal/integration/integration_test.go` provides
`newStack` (provider + lighthouse + agent), `claim`, `invite`, free-port
allocation, and stubbed `RunConfigTest`/`RunCommand`/`RunStatus`. Extend this
harness rather than duplicating it.

## Implemented Docker multi-container suite

`deploy/docker/e2e/compose.yml` runs one container per machine on a private
bridge network:

| Service | Simulated machine |
|---|---|
| `lh-a`, `lh-b` | Two independent public lighthouse/transfer hosts |
| `prov-a`, `prov-b` | Two private providers behind NAT (no published ports) |
| `dev-a` | Device that joins both providers |
| `dev-b`, `dev-c` | Additional devices used for exposure, revocation, and pin checks |

`scripts/docker-e2e.sh` builds the image, initializes each machine, claims both
lighthouses, enrolls three devices, and asserts the behavior below. The host
only invokes `docker`; every `fnd`, `fnl`, and `fn` process runs in a container.

```sh
make test-e2e-docker          # full run, cleans up afterwards
KEEP_E2E_ROOT=1 make test-e2e-docker   # keep state/logs for debugging
make test-docker              # Go unit + integration tests inside a container
```

The suite currently performs 88 checks:

- reverse claim and operator approval for two independent lighthouses
- used claim codes are rejected
- CA and control-plane fingerprint mismatches abort before consuming the invite
- dual-provider enrollment by one device, with distinct TUN devices and units
- per-membership exposure rendering and provider-scoped visibility
- admin paths return 404 through the transfer port; `/v1/ping` returns 200
- the enrollment token does not appear in lighthouse state
- provider outage keeps last-known-good state and the other membership reachable
- provider restart resumes polling
- lighthouse restart preserves the transfer port and address
- group change reissues a certificate and the agent applies it
- revocation appears only in the affected network's blocklist
- CA rotation delivers both CAs to the agent and blocks retirement
- backup/restore round trip and audit entries (no private keys)
- leaving one membership leaves the other intact

Requires Docker Engine/Compose v2 and `python3` on the orchestrator host. No
friendsnet binary, listener, or test server is started on the host.

### Implemented real-Nebula data-plane suite

`deploy/docker/e2e/nebula-compose.yml` runs a provider, a lighthouse, and two
device containers with real Nebula processes, `/dev/net/tun`, and `NET_ADMIN`.
The agent's local guardrails point at a small container-local supervisor that
starts/reloads the real `nebula` binary; the lighthouse does the same through
`nebula_start_command`.

```sh
make test-e2e-nebula
```

The suite currently performs 32 checks, including:

- real Nebula binaries built into the test image
- TUN devices `fn0` on both devices with assigned overlay IPv4 and IPv6
- peer overlay address routed through `fn0`
- `ping` from device A to device B and back, IPv4 and IPv6, 3/3 replies
- repeated ping proves the tunnel is stable
- ping still succeeds while the provider container is stopped

This is the first suite that exercises the actual data plane. It exposed and
verified a certificate-network fix: host certificates now store the address
with the containing CA prefix length (for example `10.73.14.5/24`), because
Nebula intersects those prefixes during the handshake. Full-length `/32` and
`/128` host networks caused every handshake to fail with `no vpnNetworks in
common`.

---

## S1. Provider initialization, administration, auth, and audit

Spec: `provider-control-plane/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| PCP-01 | `fnd init` in a clean directory creates provider ID, admin hash + TOTP secret, master key, encrypted control-plane key, stable fingerprint, SQLite DB, config; files are `0600`/`0700`; admin/device listeners bind loopback only. | Initialization creates provider identity; Provider starts behind NAT | C | ✅ `TestInitCreatesProvider`, `TestInitCreatesProvider` startup path |
| PCP-02 | Admin login with correct password + current TOTP sets an `HttpOnly` session cookie and redirects to the dashboard; wrong password or wrong TOTP returns `401`. | Authentication: unauthenticated access rejected | I | 🟡 `auth.TestTOTP`, `auth.TestPassword` only |
| PCP-03 | Logout and server-side session revocation invalidate the cookie; a copied cookie is rejected afterwards. | Authentication and rate limiting | I | ⬜ |
| PCP-04 | More than the configured login attempts in the window returns `429`; successful login after the window works. | Authentication and rate limiting | I | 🟡 `provider.TestRateLimiter` |
| PCP-05 | Every admin path (`/`, `/networks`, `/invites`, `/audit`, …) redirects to `/login` without a session; no admin page renders data. | Unauthenticated access is rejected | I | 🟡 only session helper shape, no HTTP sweep |
| PCP-06 | A full admin flow (login, create network, invite, revoke, CA rotate, enroll, host revoke, lighthouse claim) writes audit entries with actor, time, target, result, and no private-key material anywhere in `details`. | Enrollment is audited; Lighthouse claim is audited; No private keys in audit | C | ⬜ |
| PCP-07 | `GET /v1/version` advertises `api_version` and every supported version; `/v1/ping` returns ok without auth. | API versioning | I | 🟡 handler exists, no test |
| PCP-08 | An agent sending an unsupported API version on enroll, state, renew, and health receives `incompatible_version` naming the supported version. | Incompatible agent is rejected | I | 🟡 `TestAPIversionRejected` covers enroll only |
| PCP-09 | `fnd identity rotate` changes the fingerprint, invalidates all unused invites, and the old pin is rejected by a new join. | Identity rotation is explicit | C | ⬜ |
| PCP-10 | `network create/ls/show/delete` through the CLI; deletion is refused while a host exists and succeeds after the host is revoked/removed. | Create a network; Delete is blocked | C | 🟡 `TestNetworkUniqueness` covers creation only |
| PCP-11 | `ca ls/rotate/retire`: rotation creates a successor and dual trust bundle; retire is refused listing dependent hosts until all old-CA hosts are revoked. | CA fingerprint is visible; Successor rotation; Retirement is blocked | C | 🟡 `TestCARotationAndRetirement`, no CLI |
| PCP-12 | Expiry warning threshold configured on the provider marks the host and shows name + expiry in `host ls` and the dashboard. | Expiry is visible; Expiry warning | C | 🟡 `agent.TestStatusWarningsAreConfigurable` only |
| PCP-13 | `fnd audit` prints recent entries and `--dir` works; entries contain no key material. | Audit | D | ✅ `scripts/docker-e2e.sh` |
| PCP-14 | Migration upgrade/downgrade on a live provider directory preserves rows, and `provider.Open` applies migrations automatically. | Foundation migrations | I | ✅ `TestProviderMigrationsUpAndDown`, `TestMigrateIdempotent` |

## S2. Lighthouse initialization and reverse claim

Spec: `lighthouse-enrollment/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| LHE-01 | `fnl init` prints a claim URL containing code + TLS pin, stores only the code hash, creates identity/Nebula keys, and sets private files `0600`. A second init in the same directory fails. | Lighthouse starts first | C | ✅ `TestInitStoresOnlyHashAndPrivateFiles` (in-process), `scripts/smoke.sh` |
| LHE-02 | Provider `lighthouse claim` connects outbound; operator `fnl claim accept` binds the provider, allocates a port, provisions certificate/config, and `fnl status` reports provisioned + tunnel online. | Operator approves the provider; Lighthouse receives its certificate | I | ✅ `TestReverseClaimProvisionAndEnrollThroughTransfer`; CLI in `scripts/smoke.sh` |
| LHE-03 | Operator `fnl claim reject` closes the claim, binds nothing, and provider reports rejection. | Operator rejects the provider | I | ✅ `TestOperatorRejection` |
| LHE-04 | An expired claim code is rejected and the provider reports expiry. | Claim expires | I | ✅ `TestExpiredClaimCodeRejected` |
| LHE-05 | A second provider cannot redeem an already-claimed code. | Claim code is single use | I | ✅ `TestClaimCodeCannotBeReused` |
| LHE-06 | Claiming a missing network fails before opening a tunnel connection. | Invalid provider identity / missing network | I | ✅ `TestMissingNetworkClaimFailsBeforeConnecting` |
| LHE-07 | Claim attempts over `claim_rate_limit` are rejected, `max_pending_claims` is enforced, and a slot frees after accept/reject. | Public listener limits | I | 🟡 `lighthouse.TestTransferAndClaimLimits` (internal) |
| LHE-08 | The claim request carries only the provider public identity; no provider private key is written to lighthouse state or logs. | Provider sends only public keys | I | 🟡 token-privacy sweep only |
| LHE-09 | After a lighthouse restart, the provider reconnects using the established identity, restores the same transfer port, and no new claim code is required. | Provider reconnects without a code; Lighthouse restarts | I | ✅ `TestLighthouseRestartPreservesEndpoint` |
| LHE-10 | Operator revocation and provider `lighthouse revoke` each close the tunnel/transfer port, stop the Nebula instance, clear the binding, and issue/require a new claim code. | Provider revokes a lighthouse; Operator revokes a provider | I | ✅ `TestLighthouseRevocationClosesEndpoint`, `TestProviderRevocationClosesLighthouseEndpoint` |
| LHE-11 | Two `fnl` instances on one host use distinct keys, claim ports, transfer ports, and UDP ports; stopping one leaves the other serving. | One host serves two providers; Instances fail independently | I | 🟡 `TestMultipleInstancesHaveDistinctKeysAndPorts` |
| LHE-12 | Provisioning with a config that fails `nebula -test` keeps the previous config/certificate and reports the validation error to the provider without dropping the tunnel. | Invalid configuration is rejected; Invalid lighthouse configuration | I | 🟡 `lighthouse.TestInvalidConfigKeepsLastKnownGood` (no tunnel) |
| LHE-13 | A lighthouse certificate renewed at the 50% threshold arrives over the tunnel and is applied without a new claim code or endpoint change. | Lighthouse renewal over the tunnel; Renewal failure is isolated | I | 🟡 `TestLighthouseRenewalWithoutNewClaim` covers provider side; add lighthouse apply |
| LHE-14 | A provisioned lighthouse renders default-deny with optional ICMP and rejects any provider-supplied inbound exposure rule. | Default lighthouse exposes nothing; Provider attempts to add lighthouse exposure | I | 🟡 `lighthouse.TestRenderedFirewallIsDefaultDeny`, `TestValidateConfig` |
| LHE-15 | Claim reports public underlay address/port; a changed underlay reaches provider state, bumps the revision, and updates agent lighthouse config. | Claim reports the underlay; Public address changes | I | 🟡 `TestLighthouseUnderlayUpdateBumpsState` (no agent assertion) |

## S3. Transfer tunnel, ports, and endpoint failover

Spec: `lighthouse-transfer/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| TRF-01 | A device TCP connection to the public transfer port is piped through the provider's outbound tunnel to the loopback device API, with TLS end to end. | Provider behind NAT is reachable; Lighthouse forwards encrypted bytes | I | ✅ `TestReverseClaimProvisionAndEnrollThroughTransfer` |
| TRF-02 | First provider connection allocates a port from the configured range; reconnects/restarts restore the same mapping; a second provider never gets the same port. | Port is reserved for a provider; Mapping survives reconnects; Port conflict is refused | I | 🟡 `lighthouse.TestTransferPortAllocationRefusesConflict` |
| TRF-03 | With the provider tunnel down, the transfer listener refuses/closes connections and does not serve cached content; existing Nebula state is untouched. | Provider tunnel is down; Existing overlay traffic continues | I | 🟡 offline test asserts agent view only |
| TRF-04 | A full enrollment + state exchange leaves neither token nor state body readable in lighthouse files/logs/tunnel metadata. | Tokens are not exposed to the lighthouse; Lighthouse sees only metadata | I | 🟡 `TestRenewalThroughTransferOfflineToleranceAndTokenPrivacy` sweeps files for the token only |
| TRF-05 | An agent using a wrong control-plane pin aborts before the TLS payload, and the invite token remains unused. | Lighthouse cannot forge a provider; Fingerprint mismatch | I | ✅ `TestWrongPinIsRejectedBeforeEnrollment` |
| TRF-06 | With two registered lighthouses, invites and state advertise both endpoints in order; the first dead endpoint fails over to the second. | Multiple lighthouses are advertised; First endpoint fails | I | 🟡 `TestEndpointFailover` injects a dead endpoint; real two-lighthouse registration is missing |
| TRF-07 | Endpoint lists updated in state replace the local list and are used on the next poll. | Endpoint list is updated | I | ⬜ |
| TRF-08 | Transfer connections over `max_transfer_connections` are refused and released slots are reusable. | Connection and rate limits | I | 🟡 `lighthouse.TestTransferAndClaimLimits` |
| TRF-09 | `/admin`, `/login`, `/networks`, `/audit` return 404 through the public transfer port; only `/v1/*` is routed. | Admin UI is not exposed through transfer | I | ✅ `TestAdminPathsUnreachableThroughDeviceAPI` |
| TRF-10 | One provider tunnel failure leaves the other provider's transfer port and tunnel usable. | One provider fails | D | ✅ `scripts/docker-e2e.sh` |
| TRF-11 | A provider's public IP/underlay change reconnects the tunnel and preserves the advertised transfer endpoint. | Provider reconnects after an address change | I | 🟡 lighthouse restart path only |
| TRF-12 | Unknown/revoked provider cannot open a transfer port or tunnel. | Unknown provider cannot claim a port; Revoked provider loses its endpoint | I | 🟡 revocation covered; unknown-provider attempt missing |

## S4. Invites and enrollment

Spec: `enrollment/spec.md`, `federation/spec.md` (invite trust).

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| ENR-01 | A device redeems a valid invite through the transfer endpoint and receives a v2 certificate with dual-stack addresses and approved groups, plus CA bundle, blocklist, lighthouses, endpoints, catalog, and revision. | Valid invite is consumed; Certificate contains assigned identity | I | ✅ `TestReverseClaimProvisionAndEnrollThroughTransfer` |
| ENR-02 | Reusing a consumed invite returns an error and signs no certificate. | Reused invite is rejected | I | ✅ `TestInviteSingleUseExpiryRevocationAndLighthouseRequirement` |
| ENR-03 | An expired invite is rejected with an expiry error and no certificate. | Expired invite is rejected | I | ✅ same test |
| ENR-04 | A revoked unused invite cannot be redeemed. | Revoke unused invite | I | ✅ same test |
| ENR-05 | `invite create` is refused until the network has a registered lighthouse. | Invitations / Create a network | I | ✅ same test |
| ENR-06 | A malformed token, bad public key, or network mismatch returns an error and creates no device/host/certificate. | Invalid request produces no certificate | I | 🟡 some unit paths; add negative table |
| ENR-07 | The same device key redeems a second invite on the same provider and gets a second membership without a duplicate device record. | Second membership uses the existing device | I | ⬜ |
| ENR-08 | A device reporting a local route overlapping the IPv4 prefix receives an IPv6-only certificate; the agent applies it. | IPv4 conflict produces an IPv6-only certificate | I | 🟡 `TestIPv4ConflictYieldsIPv6Only` (agent not involved) |
| ENR-09 | The enrollment request contains public keys and metadata only; a request containing private-key fields is rejected/never produced. | Enrollment contains no private key | I | 🟡 `TestKeyFileModes` only |
| ENR-10 | Interactive join displays provider, network, CA fingerprint, control-plane fingerprint, endpoints, proposed name/groups and stops before any network exchange if declined. | Interactive confirmation | I | ✅ `TestInteractiveConfirmationStopsBeforeNetwork` |
| ENR-11 | Non-interactive join without both `--expected-cp` and `--expected-ca` fails; both flags allow enrollment. | Non-interactive enrollment requires expected fingerprints | I | ✅ `TestNonInteractiveRequiresFingerprints` |
| ENR-12 | A mismatched expected CA or control-plane fingerprint aborts before sending the token; the token remains redeemable. | Non-interactive fingerprint mismatch; Mismatched CA fingerprint | I | 🟡 CP pin covered; CA mismatch missing |
| ENR-13 | Enrollment against an offline provider fails before consuming the token and reports the provider unreachable. | Provider is offline | I | ⬜ |
| ENR-14 | Enrollment tries the advertised endpoints in order and succeeds when a later one reaches the provider. | Endpoint failover during enrollment | I | ✅ `TestEndpointFailover` |
| ENR-15 | The invite URL fragment/carried payload contains provider ID, provider name, network ID/name, control-plane pin, CA pin, endpoint list, token, expiry, proposed name/groups. | Agent shows the trust anchor; Invite creation | I | 🟡 `invite.TestRoundTrip`, `docs` examples |
| ENR-16 | Enrollment attempts over the rate limit return `429` temporarily and succeed after the window. | Enrollment rate limit | I | 🟡 `TestRateLimiter` only |
| ENR-17 | Two independent providers map the same device key to separate devices and never contact each other. | Same device joins two providers; No global identity | I | ✅ `TestTwoProvidersAreIsolated` (same agent, separate stacks) |
| ENR-18 | Joining with the same provider display name on two providers is distinguished by provider ID + pin in status and config keys. | Display name collision | I | 🟡 two-provider test uses same network name only |

## S5. Overlay addressing and conflict detection

Spec: `overlay-addressing/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| OVL-01 | Creating many networks yields distinct random IPv6 ULA and IPv4 `/24` prefixes, not a fixed default. | Independent networks get distinct prefixes; Random prefix generation | I | ✅ `TestNetworkPrefixesAndCA`, `TestNetworkUniqueness` |
| OVL-02 | A dual-stack enrollment certificate is v2 and contains exactly one IPv6 and one IPv4 overlay address from the declared prefixes. | Dual-stack certificate | I | ✅ `TestEnrollmentThroughProxyAndStateAuth` |
| OVL-03 | Agent rejects out-of-prefix membership or lighthouse addresses and refuses to apply the membership. | Out-of-prefix address is rejected | I | 🟡 `TestInvalidStateRejected` (not through Apply) |
| OVL-04 | A new membership whose prefix overlaps an existing membership is refused with both network names; the existing instance is unaffected. | Membership-to-membership conflict | I | 🟡 `TestConflictDetection`, `TestApplyRejectsConflictingPrefix` |
| OVL-05 | A membership whose prefix overlaps a local interface route is refused and names the local route. | Local route conflict | I | 🟡 detector unit only |
| OVL-06 | Dual-stack lighthouse renders both overlay addresses in `static_host_map` and the lighthouse host list; IPv6-only renders only IPv6. | Dual-stack lighthouse mapping | I | ✅ `TestRenderDualStackAndLighthouse`, `TestRenderIPv6Only` |
| OVL-07 | A provider reachable only through a transfer endpoint adds no overlay route/static-map entry for the provider. | Provider behind NAT has no overlay route | I | 🟡 `TestConflictDetection` comment |
| OVL-08 | Non-lighthouse instances use `listen.port: 0`; a lighthouse uses its fixed configured port. | Dynamic client port | I | ✅ render + lighthouse config tests |

## S6. Agent reconciliation and health

Spec: `agent-reconciliation/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| REC-01 | A correctly signed state request through a transfer endpoint is accepted. | Valid signature is accepted | I | ✅ `TestEnrollmentThroughProxyAndStateAuth` |
| REC-02 | A request signed for provider A replayed to provider B is rejected. | Wrong provider is rejected | I | ✅ same test |
| REC-03 | The same signature remains valid after the transfer endpoint changes. | Lighthouse change does not break the signature | I | ✅ `signing.TestEndpointChangeDoesNotInvalidate` |
| REC-04 | A timestamp outside clock skew is rejected as stale. | Stale request is rejected | I | ✅ `TestEnrollmentThroughProxyAndStateAuth`, `signing.TestStaleRequest` |
| REC-05 | The exact same signed request replayed is rejected (nonce/used-nonce state). | Replay protection | I | ✅ `TestSignedRequestReplayRejected` |
| REC-06 | First endpoint unreachable, second reachable: sync succeeds and records the endpoint in use. | First endpoint fails | I | ✅ `TestEndpointFailover`, status endpoint test |
| REC-07 | State advertises a newer endpoint list; the agent records it and uses it on the next poll. | Endpoint list is updated | I | ⬜ |
| REC-08 | Every endpoint fails: sync reports unreachable, keeps last-known-good config/state, and backs off. | No endpoint works; Provider outage does not stop the tunnel | I | ✅ `TestRenewalThroughTransferOfflineToleranceAndTokenPrivacy` |
| REC-09 | An older revision is ignored and keeps current config; a newer valid revision is applied and recorded. | Stale revision is ignored; New revision is applied | I | 🟡 `TestOlderRevisionIsIgnored` (Apply only) |
| REC-10 | A generated config that fails `nebula -test` leaves the previous files intact and reports the validation error. | Invalid configuration rolls back | I | ✅ `TestAtomicApplyRollsBack` |
| REC-11 | A successful apply replaces files, reloads/restarts the unit, and confirms health before recording the revision. | Successful apply | I | ✅ `TestAtomicApplyRollsBack` success path, `TestAddressRenewalWithoutChangeReloads` |
| REC-12 | A post-reload health failure restores the last-known-good files and revision. | Atomic application | I | ✅ `TestAtomicApplyRollsBackOnHealthFailure` |
| REC-13 | Two memberships produce distinct TUN devices, service units, config dirs, and endpoints; both units start. | Two memberships run independently | I | ✅ `TestTwoProvidersAreIsolated` |
| REC-14 | One membership's instance fails: the other stays running and the failure is reported for only that membership. | Instance failure is isolated | I | ⬜ |
| REC-15 | A poll records applied revision, certificate fingerprint/expiry, instance state, last handshake, endpoint in use, and agent version; provider exposes last-seen. | Provider sees host health | I | ✅ `TestReverseClaimProvisionAndEnrollThroughTransfer`, `agent.TestHealthReports...` |
| REC-16 | After the agent stops polling, the provider marks the host stale after `stale_after_seconds`, and not before. | Offline host is visible | I | ⬜ |
| REC-17 | Recovery after outage resumes polling and applies a newer revision without deleting local state. | Recovery resumes polling | D | ✅ `scripts/docker-e2e.sh` |
| REC-18 | `fn leave` removes only that membership's instance, config, keys, and state; other memberships keep their units. | Leave one network; Other memberships continue | I | ✅ `TestLeaveOneMembershipKeepsOthers` |
| REC-19 | `fn status` lists every provider, endpoint, membership, TUN, unit, addresses, groups, expiry, revision, instance state, endpoint in use, and effective exposure. | Owner sees all memberships | I | ✅ `TestStatusReportsEveryMembership`, `TestStatusReportsAllProvidersAndEndpoint` |

## S7. Certificate lifecycle

Spec: `certificate-lifecycle/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| CERT-01 | At ≤50% of lifetime the agent requests renewal; provider re-signs the same public key/identity/addresses/groups with `NotAfter` capped by the CA. | Renewal at threshold | I | ✅ `TestRenewalThroughTransferOfflineToleranceAndTokenPrivacy`, `TestRenewalRevocationAndBlocklist` |
| CERT-02 | Above 50% the agent does not request renewal. | No early renewal | I | 🟡 `agent.TestNeedsRenewal` only |
| CERT-03 | Renewal through a transfer endpoint applies the new certificate with a reload and no new invite; existing tunnels survive (reload, not restart). | Renewal through a transfer endpoint; Tunnel survives renewal | I | ✅ renewal + reload test; tunnel survival is `H` |
| CERT-04 | A renewed certificate with changed addresses restarts the instance and reports the interruption. | Address change requires restart | I | ✅ `TestAddressChangeRestarts` |
| CERT-05 | An expired certificate is reissued with the existing device API key, no new invite, and the instance recovers. | Expired certificate is reissued | I | ✅ `TestRenewalThroughTransferOfflineToleranceAndTokenPrivacy` |
| CERT-06 | Revoking a host adds only its fingerprint to that network's blocklist; other networks and the other provider's blocklist are unchanged. | Revocation is scoped | I | ✅ `TestTwoProvidersAreIsolated`, `TestRenewalRevocationAndBlocklist` |
| CERT-07 | The agent applies the blocklist to the correct membership and a revoked peer's handshake is rejected. | Revoked host is rejected | H | 🟡 blocklist propagation covered; real handshake missing |
| CERT-08 | CA rotation distributes a trust bundle with old + new CA to every agent's state. | Trust bundle contains both CAs | D | ✅ `scripts/docker-e2e.sh` |
| CERT-09 | A host that has not renewed keeps working with its old-CA cert while peers trust both CAs. | Old certificates remain valid | H | ⬜ |
| CERT-10 | Retirement is refused while a live old-CA host exists and reports the dependent hosts; succeeds after revocation/renewal. | Retirement is blocked | I | ✅ `TestCARotationAndRetirement` |
| CERT-11 | A database-only copy cannot decrypt the CA key; the real provider can sign. | Database leak does not expose CA keys | I | ✅ `pki.TestControlPlaneKeyProtectedByMaster` / CA encryption test |
| CERT-12 | Signing with an expired CA is refused with an expired-CA error. | Expired CA cannot sign | I | ✅ `TestExpiredCARefusesSignature` |
| CERT-13 | Provider `host ls` and `fn status` show each certificate's expiry. | Expiry is visible | I | 🟡 status/provider fields exist, no combined assertion |
| CERT-14 | Warning thresholds on provider and agent are configurable and fire inside the window only. | Expiry warning | I | 🟡 agent test only |
| CERT-15 | Changing a host's groups reissues the certificate with new groups and same addresses; the agent applies it on the next sync. | Group change reissues certificate | D | ✅ `scripts/docker-e2e.sh` |
| CERT-16 | Lighthouse renewal over the tunnel applies the new cert without a claim code and keeps last-known-good on rejected config. | Lighthouse renewal over the tunnel | I | 🟡 provider side covered; lighthouse apply missing |

## S8. Device exposure

Spec: `device-exposure/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| EXP-01 | `fn expose add/ls/rm` round-trips `expose.yaml` and the file remains the only source of truth. | Local exposure source of truth | C | ✅ `TestExposureYAMLRoundTrip`; CLI in `scripts/smoke.sh` |
| EXP-02 | A provider state/invite containing an exposure hint does not change the local policy until the owner accepts it. | Provider cannot add exposure; Hint is not automatically applied | I | ⬜ |
| EXP-03 | With no exposure entries, the rendered firewall allows only inbound ICMP and drops all other inbound/outbound by baseline. | No exposure configured; Default-deny baseline | I | ✅ render tests |
| EXP-04 | Exposing a port to a group emits an inbound rule requiring that group. | Group-based exposure | I | ✅ `TestExposureIsolationAndRules` |
| EXP-05 | Exposing a port to `host:name` emits a host-name rule; unknown host names are rejected. | Host-based exposure | I | 🟡 rendering only; unknown host tested |
| EXP-06 | Unknown group names are rejected with a clear error naming the group. | Unknown group | I | ✅ `TestExposureValidation` |
| EXP-07 | Ports on the denied list and ports outside the allowed list are refused with an explanation. | Locally denied port | I | ✅ `TestExposureValidation` |
| EXP-08 | SSH exposed on network A appears only in A's config; Grafana on B appears only in B's config. | SSH exposed on one network only | I | ✅ `TestExposureIsolationAndRules`, `TestEffectiveExposureIsScopedPerProvider` |
| EXP-09 | Provider A sees only membership A's effective rules; provider B sees only B's. | Provider sees only its membership | I | ✅ `TestEffectiveExposureIsScopedPerProvider` |
| EXP-10 | `fn status` lists every membership's effective exposure. | Owner sees all memberships | I | 🟡 status test lacks exposure assertion |
| EXP-11 | A malicious provider state containing firewall/path/TUN/port/DNS/route/hook fields is rejected at strict decode, no partial config is applied, and the error names the unsupported field. | Malicious provider state is rejected | I | 🟡 `TestInvalidStateRejected` (decode only) |
| EXP-12 | Golden configs cover dual-stack, IPv6-only, lighthouse, and two-membership layouts. | Exposure rendering | I | ✅ `TestRender*` family |

## S9. Federation and isolation

Spec: `federation/spec.md`.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| FED-01 | Two providers with their own CAs and lighthouses operate without contacting each other; each enrolls and serves devices independently. | Two providers operate without coordination | I | ✅ `TestTwoProvidersAreIsolated` |
| FED-02 | One device joins two providers and gets two independent Nebula instances, CAs, certs, addresses, endpoints, and lifecycles. | One device joins two providers | I | ✅ same |
| FED-03 | Revoking/rotating/losing one provider does not stop the other membership's instance or config. | Provider cannot affect another membership; Provider or lighthouse outage is isolated | I | 🟡 revoke covered; rotation/outage not |
| FED-04 | An existing Nebula tunnel survives the provider transfer tunnel going offline until certificate expiry. | Independent lifecycle; Existing overlay traffic continues | H | ⬜ |
| FED-05 | Two providers using the same display name are distinguished by provider ID + fingerprint in status and membership keys. | Display name collision | I | ⬜ |
| FED-06 | A device key enrolled with provider A is independently registered when redeeming provider B's invite; provider A is not consulted. | Same device joins two providers | D | ✅ `scripts/docker-e2e.sh` |
| FED-07 | No shared global identity/directory exists: deleting/stopping provider A leaves provider B's operations unchanged. | No global identity; Independent providers | I | 🟡 |
| FED-08 | A provider with no public inbound address still enrolls a device (lighthouse-only path). | Provider behind NAT | I | ✅ `TestReverseClaimProvisionAndEnrollThroughTransfer` |

## S10. CLI quickstart and operational acceptance

Spec: tasks 9–11, `docs/quickstart.md`, `docs/deployment.md`,
`docs/release-checklist.md`.

| ID | Test case | Spec intent | Tier | Status |
|---|---|---|---|---|
| E2E-01 | Friend quickstart: install agent, `fn join`, `fn status`, `fn provider ls`, `fn expose add/ls/rm`, `fn sync`, `fn leave` against a running provider + lighthouse. | Quickstart works end to end | C | 🟡 `scripts/smoke.sh` (no expose rm, no provider ls) |
| E2E-02 | Private-provider acceptance: `fnd` behind NAT claims a lighthouse; device enrolls through the transfer endpoint; state and renewal work; existing Nebula tunnels survive provider offline. | Task 11.1 | C/H | 🟡 in-process; no real tunnel survival |
| E2E-03 | Two-provider acceptance: one device joins two providers with different lighthouses, exposes different services, renews one membership, revokes the other, and survives one provider outage. | Task 11.3 | I/C | 🟡 pieces exist, no single acceptance test |
| E2E-04 | 10 hosts across two networks and two lighthouses enroll, appear in status, renew, and revoke without manual intervention. | Task 11.6 | I | 🟡 `TestTenHostsAcrossTwoNetworksAndTwoLighthouses` uses fake proxies |
| E2E-05 | Multi-lighthouse mobility: provider IP change, first endpoint failure, lighthouse restart, port persistence, endpoint list update from state, no invite regeneration. | Task 11.5 | I | 🟡 restart + failover only |
| E2E-06 | Transfer security suite: pin mismatch rejected, token/state unreadable by lighthouse, admin UI unavailable through transfer, claim code single-use and expiring. | Task 11.4 | I | ✅ pieces; assemble one suite |
| E2E-07 | `make build`, `make dist`, checksums, and each artifact's `version` output match the expected version. | Release packaging | C | ✅ `make install-check`; add to CI script |
| E2E-08 | `deploy/install.sh` works with `SRC=bin` and with extracted `dist/<version>`; binaries land with correct modes; systemd units installed. | Deployment notes | C/H | ⬜ |
| E2E-09 | `fnd backup` + `fnd restore` into a clean dir preserves networks, CAs, hosts, invites, and lighthouse registrations; the restored provider serves a state request. | Backup and restore | I | ✅ `TestBackupRestorePreservesInventory`; add serve-after-restore |
| E2E-10 | Provider upgrade/rollback: start old binary, create state, replace binary, start new, verify data; restore backup on rollback. | Upgrade/rollback | C | ⬜ |
| E2E-11 | Unauthenticated admin endpoints are rejected and the admin listener never binds a public address in the generated config. | Authentication; Provider behind NAT | C | 🟡 config test, no bind assertion |
| E2E-12 | Documented commands in `docs/*.md` all parse/run; examples stay in sync with the API. | Docs contract | I | ✅ `docs.TestDocumentedExamplesParse` |

## S11. Real Nebula data plane (host tier)

These cannot run in the default unit test environment. Gate them behind a build
tag or `scripts/integration-host.sh`, and run on a Linux host/VM with
`/dev/net/tun`, root, `nebula`, and systemd available.

| ID | Test case | Spec scenario | Tier | Status |
|---|---|---|---|---|
| NEB-01 | Two agents join the same network through a lighthouse and `ping` each other over the overlay using the issued dual-stack addresses. | Dual-stack certificate; Lighthouse discovery | D | ✅ `scripts/docker-e2e-nebula.sh` |
| NEB-02 | A port exposed to a group is reachable from a member of that group and dropped from a non-member; unexposed ports are dropped. | Group-based exposure; Unknown inbound traffic | H | ⬜ |
| NEB-03 | Certificate renewal with the same addresses reloads Nebula and an established `ping` stream continues without re-handshake failure. | Tunnel survives renewal | H | ⬜ |
| NEB-04 | A revoked host's fingerprint in the blocklist causes peers to reject its handshake. | Revoked host is rejected | H | ⬜ |
| NEB-05 | During a provider outage, existing overlay traffic continues between already-enrolled devices. | Provider outage does not stop the tunnel | D | ✅ `scripts/docker-e2e-nebula.sh` |
| NEB-06 | An IPv6-only device can still reach dual-stack peers and the lighthouse over IPv6. | IPv6-only certificate | H | ⬜ |
| NEB-07 | Two memberships run two TUN devices and two systemd units simultaneously with no route/port collisions. | Two memberships run independently | H | ⬜ |

---

## Coverage summary

| Capability | Cases | ✅ | 🟡 | ⬜ |
|---|---:|---:|---:|---:|
| Provider control plane (S1) | 14 | 3 | 8 | 3 |
| Lighthouse enrollment (S2) | 15 | 8 | 7 | 0 |
| Lighthouse transfer (S3) | 12 | 4 | 7 | 1 |
| Enrollment (S4) | 18 | 9 | 7 | 2 |
| Overlay addressing (S5) | 8 | 4 | 4 | 0 |
| Agent reconciliation (S6) | 19 | 15 | 1 | 3 |
| Certificate lifecycle (S7) | 16 | 10 | 5 | 1 |
| Device exposure (S8) | 12 | 8 | 3 | 1 |
| Federation (S9) | 8 | 4 | 2 | 2 |
| CLI / operational (S10) | 12 | 4 | 6 | 2 |
| Real data plane (S11) | 7 | 2 | 0 | 5 |
| **Total** | **141** | **71** | **50** | **20** |

## Priority gaps

Implement in this order. The first three are the most valuable because they
turn existing component coverage into full-path guarantees.

1. **Enrollment negative matrix (ENR-06, ENR-07, ENR-12, ENR-13).** Add a
   table-driven integration test around `agent.Join` and raw signed HTTP:
   bad token, bad key, network mismatch, CA mismatch, offline provider, and a
   second invite for an existing device. Assert the token is not consumed on
   every failure.
2. **Admin HTTP and audit flow (PCP-02..PCP-06, PCP-09, PCP-13).** Start
   `provider.NewServer` with the admin listener, fetch the login page, compute a
   TOTP with `auth`, log in, then drive network/invite/CA/host/lighthouse
   actions and assert both the responses and `fnd audit` output.
3. **CLI parity suite (E2E-01..E2E-06, E2E-08).** Extend `scripts/smoke.sh`
   into focused scripts: `integration-enrollment.sh`, `integration-admin.sh`,
   `integration-mobility.sh`, `integration-packaging.sh`. This catches flag and
   output regressions the in-process tests cannot see.
4. **State/health lifecycle (REC-07, REC-14, REC-16, REC-17, CERT-15).**
   Extend `newStack` with a controllable clock and a membership-level failure
   hook; assert endpoint-list replacement, stale thresholds, recovery, and
   group-change application.
5. **Agent-side certificate and blocklist application (CERT-07, CERT-08,
   CERT-16, LHE-12, LHE-13).** Assert on the agent's rendered config and
   membership files, not just provider records.
6. **Exposure-hint and malicious-state paths (EXP-02, EXP-10, EXP-11).** Send
   a hint and a state containing local fields through the real transfer tunnel;
   verify no partial apply and a clear status warning.
7. **Real data plane (S11).** Add the opt-in host suite last; it validates what
   stubs cannot (handshakes, firewall enforcement, reload survival).

## Suggested file layout

```text
internal/integration/
  integration_test.go        # existing stack + helper
  enrollment_test.go         # S4, S5
  admin_test.go              # S1 (HTTP + audit)
  transfer_test.go           # S3, S2 negative paths
  reconciliation_test.go     # S6, S7 agent-side
  exposure_test.go           # S8
  federation_test.go         # S9
  cli_test.go                # S10 (builds binaries via go build)
  dataplane_test.go          # S11, //go:build nebula_dataplane

scripts/
  smoke.sh                   # keep as the fast CLI smoke
  integration-enrollment.sh
  integration-admin.sh
  integration-mobility.sh
  integration-packaging.sh
  integration-host.sh        # privileged, opt-in
```

## Test data and determinism

- Always use `t.TempDir()` and loopback listeners; never fixed ports.
- Inject clocks via `provider.Service.Now` and `agent.Agent.Now`; never
  `time.Sleep` for threshold tests.
- Stub external commands (`nebula -test`, systemctl, reload/restart, status)
  in `I` tests and assert the recorded command/invocation.
- For `C` tests, use the same strategy as `scripts/smoke.sh`: free-port
  allocation via a short Python helper, stub commands in `config.json`, and a
  cleanup trap that kills provider/lighthouse processes.
- For token/privacy assertions, walk both provider and lighthouse directories
  and fail if the token or any `PRIVATE KEY` block appears outside the agent's
  own key files.
- For `H` tests, require `FN_TEST_DATA_PLANE=1` and skip with a clear reason
  when `nebula`, root, `/dev/net/tun`, or systemd is unavailable.
