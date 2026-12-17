# Integration test catalog

This catalog maps the host-facing lighthouse control path to automated tests.
The provider has no device API; the host-facing path is the lighthouse cache,
preamble, invitation relay, and provider-push behavior.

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
| `C` | CLI black-box: builds `fnd`/`fn`/`fnl`, runs them in temporary directories with real loopback listeners. | `scripts/smoke.sh` |
| `D` | Multi-container Docker: one container per machine, all traffic on a private compose bridge, no host ports. | `make test-e2e-docker` |
| `H` | Host/privileged: real systemd units, TUN devices, Nebula binaries, UDP discovery and handshakes. | `make test-e2e-nebula` |

The in-process harness in `internal/integration/integration_test.go` provides
`newStack` (provider + agent), `addLighthouse`, `claim`, `invite`, free-port
allocation, and stubbed `RunConfigTest`/`RunCommand`/`RunStatus`.

## H1. Host authentication and admission

Spec: `lighthouse-state-cache/spec.md`, `agent-reconciliation/spec.md`.

| ID | Test case | Tier | Status |
|---|---|---|---|
| HAC-01 | A valid `state` preamble bound to the provider, network, lighthouse, device key, timestamp, and nonce is served the cached entry. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| HAC-02 | A preamble with no signature, a wrong provider/network/lighthouse, a timestamp outside five minutes, or a replayed nonce is rejected before cache access. | I | ✅ `signing.TestHostPreambleSignature`, `TestUnknownDeviceAndReplayRejected` |
| HAC-03 | An unknown device with a valid signature receives `not_found` and no state. | I | ✅ `TestUnknownDeviceAndReplayRejected` |
| HAC-04 | A revoked device entry is deleted and subsequent fetches are refused. | I | ✅ `TestProviderPushRenewalAndRevocation` |
| HAC-05 | Enrollment admission requires a published, unexpired invite hash at the designated lighthouse. | I | ✅ `TestInviteScopedToDesignatedLighthouse` |
| HAC-06 | A non-designated lighthouse rejects the invite hash. | I | ✅ `TestInviteScopedToDesignatedLighthouse` |
| HAC-07 | Enrollment is refused while the provider tunnel is down and the invite is not consumed. | I | ✅ `TestOfflineCacheAndEnrollmentRefusal` |
| HAC-08 | Enrollment through the designated endpoint succeeds after the provider reconnects. | I | ✅ `TestOfflineCacheAndEnrollmentRefusal` |
| HAC-09 | Two simultaneous enrollments through the same lighthouse both complete on independent provider streams. | I | ✅ `TestConcurrentEnrollments` |

## H2. Cache, state envelope, and provider publication

Spec: `lighthouse-state-cache/spec.md`, `provider-control-plane/spec.md`.

| ID | Test case | Tier | Status |
|---|---|---|---|
| CAC-01 | The lighthouse stores one opaque provider-signed, host-encrypted entry per device key and never the raw token. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| CAC-02 | A newer revision replaces an entry; an older revision is ignored; equal revisions with different state IDs are rejected atomically. | I | ✅ `lighthouse.TestCacheUpdateOrderingAndConflicts` |
| CAC-03 | A full snapshot sent on every tunnel connection converges the cache after reconnect. | I | ✅ `TestOfflineCacheAndEnrollmentRefusal` |
| CAC-04 | Network-wide changes (groups, CA rotation, revocation, endpoints) publish every affected host. | I | ✅ `TestProviderPushRenewalAndRevocation`, provider tests |
| CAC-05 | The provider has no device listener; only the configured admin listener is opened (HTTPS by default with a stored self-signed certificate). | I/C/D | ✅ `TestInitCreatesProvider`, `TestServerRunHTTPSByDefault`, `TestServerRunPlainHTTPLoopbackOptOut`, `scripts/docker-e2e.sh` (`provider has no reachable device listener`) |
| CAC-06 | The agent verifies the provider signature and provider/network/host/device/revision/state-ID binding before decrypting. | I | ✅ `pki.TestSealAndOpen`, `pki.TestStateEnvelopeCanonicalBindsMetadata`, agent client |
| CAC-07 | A tampered ciphertext, wrong host Nebula key, misbound entry, or wrong state ID is rejected. | I | ✅ `pki.TestSealAndOpen` |
| CAC-08 | The provider admin listener serves HTTPS by default and generates, stores encrypted, reuses, regenerates, and backup-preserves its self-signed certificate with the configured SAN set. | I | ✅ `TestServerRunHTTPSByDefault`, `TestAdminTLSCertificateLifecycle`, `TestBackupRestorePreservesAdminTLSCertificate`, `TestAdminTransportHTTPSByDefault` |
| CAC-09 | Plaintext admin is allowed on loopback or on a non-loopback bind with an `https://` `admin_public_url`; non-loopback plaintext without one is refused and non-HTTPS public URLs are rejected. | I | ✅ `TestValidateAdminTransport`, `TestServerRunPlainHTTPLoopbackOptOut`, `TestServerRunNonLoopbackPlaintextWithoutPublicURLFails`, `TestAdminTransportHTTPProxyPublicURL` |
| CAC-10 | Effective HTTPS (provider TLS or an HTTPS public URL) sets HSTS, `Secure` session cookies, and effective-origin checks; loopback plaintext sends neither HSTS nor `Secure` cookies and keeps relative console URLs. | I | ✅ `TestAdminTransportHardening`, `TestAdminOpaqueOriginUnderEffectiveHTTPS`, `TestAdminSelfRevocationClearsSecureCookie`, `TestAdminOriginCheck`, `TestAdminTransportHTTPSByDefault`, `TestAdminTransportHTTPProxyPublicURL` |

## H3. Invitations and enrollment

Spec: `enrollment/spec.md`.

| ID | Test case | Tier | Status |
|---|---|---|---|
| ENR-01 | An invite names exactly one designated lighthouse and carries only its endpoint. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| ENR-02 | Each invite carries fresh control-plane signing and X25519 encryption public keys; the provider stores the private key encrypted. | I | ✅ provider invite tests, `TestEnrollmentDirectAndInviteLifecycle` |
| ENR-03 | The host encrypts the acceptance to the invite key; only the provider can decrypt it and the lighthouse sees opaque bytes. | I | ✅ `pki.TestSealAndOpen`, relay path in `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| ENR-04 | Successful enrollment returns the initial state and publishes the host entry plus designated-lighthouse invite deletion. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| ENR-05 | Rejected enrollment publishes no host state and leaves the invite until expiry or explicit deletion. | I | ✅ provider invite lifecycle tests, offline refusal |
| ENR-06 | A lost enrollment response is recoverable by fetching the initial entry from the lighthouse cache. | I | ✅ `LighthouseClient.Enroll` fallback; `TestLighthouseOnlyEnrollmentAndObservedActivity` fetches after join |
| ENR-07 | The agent never dials the provider; only the lighthouse endpoint is used. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| ENR-08 | Interactive confirmation and non-interactive trust-anchor requirements still stop before network exchange. | I | ✅ `agent.TestInteractiveConfirmationStopsBeforeNetwork`, `TestNonInteractiveRequiresFingerprints` |

## H4. Provider-push renewal, revocation, and observations

Spec: `certificate-lifecycle/spec.md`, `provider-control-plane/spec.md`.

| ID | Test case | Tier | Status |
|---|---|---|---|
| LIF-01 | At 50 percent remaining, the provider reissues and publishes the new entry without a host request. | I | ✅ `TestProviderPushRenewalAndRevocation` |
| LIF-02 | An expired certificate is reissued and published without a new invite. | I | ✅ `TestProviderPushRenewalAndExpiryRecovery` |
| LIF-03 | The agent applies a newer cached revision and does not request renewal. | I | ✅ `TestProviderPushRenewalAndRevocation` |
| LIF-04 | Revocation deletes the cached entry and publishes the blocklist to the remaining hosts. | I | ✅ `TestProviderPushRenewalAndRevocation` |
| LIF-05 | Group changes, CA rotation, and endpoint changes publish updated entries. | I | ✅ provider tests, `TestInviteScopedToDesignatedLighthouse` |
| LIF-06 | The lighthouse reports only device key, host ID, served revision, and observation time; the provider never receives host health details. | I | ✅ `TestLighthouseOnlyEnrollmentAndObservedActivity` |
| LIF-07 | Observations made while the provider is offline are retained and delivered on reconnect. | I | ✅ `TestOfflineCacheAndEnrollmentRefusal` |

## Docker suite

`deploy/docker/e2e/compose.yml` runs one container per simulated machine on a
private bridge. `scripts/docker-e2e.sh` claims lighthouses, enrolls devices,
and checks:

- reverse claim and operator approval
- provider has no published device port
- provider admin health check over HTTPS with its self-signed certificate
  (`curl -kfsS https://127.0.0.1:8444/login`)
- invite scope, encrypted acceptance relay, and token privacy
- cached state and provider offline behavior
- provider-push renewal, group changes, revocation, and blocklists
- CA rotation and backup/restore

`make test-e2e-nebula` additionally runs real Nebula processes with
`/dev/net/tun` and verifies IPv4/IPv6 pings across the overlay, including
during a provider outage. It does not use a provider device API.
