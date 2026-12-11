# Tasks

## 1. Wire types and cryptography

- [x] 1.1 Add the `enroll` and `state` host-authentication preamble, cache update envelope, per-host entry, invite record, host observation, and state-envelope types to `internal/apiv1`; verify with strict decode tests for known and unknown fields.
- [x] 1.2 Add provider control-plane signing public key and per-invite encryption public key to the invite and trust-anchor types; verify the invite/state round trip and update `docs/examples/` fixtures.
- [x] 1.3 Add a provider migration for the per-invite X25519 private key encrypted with the master key, its public key, and the designated lighthouse ID; verify `TestProviderMigrationsUpAndDown` covers the new version.
- [x] 1.4 Implement canonical host-authentication signing for provider, network, lighthouse, purpose, invite hash, timestamp, and nonce; verify tests for valid, stale, replayed, wrong-audience, and tampered preambles.
- [x] 1.5 Implement provider-signed and host-encrypted per-host state envelopes with ephemeral X25519, HKDF-SHA256, AES-256-GCM, and metadata-bound associated data; verify decryption, tampering, wrong-host-key, and wrong-binding tests.
- [x] 1.6 Implement the encrypted invite-acceptance envelope using the per-invite X25519 key; verify only the matching provider private key decrypts it and the lighthouse cannot read the payload.
- [x] 1.7 Document the preamble, state envelope, invite acceptance, per-invite key, and observation contracts in `docs/api-v1.md`; verify `go test ./docs` passes.

## 2. Provider publish-only control plane

- [x] 2.1 Remove the provider device API listener and signed device request handlers, leaving only the loopback administration listener; verify the provider starts without a device port and existing admin tests pass.
- [x] 2.2 Remove the provider tunnel's device-API stream dialing and replace it with invitation-relay handling; verify an accepted relay stream is decrypted, validated, answered, and closed.
- [x] 2.3 Select exactly one designated lighthouse per invite, persist its ID, include only its transfer endpoint in the invite, generate a fresh per-invite X25519 keypair, encrypt the private key with the master key, expose the public key, and clear the key on consumption, revocation, or expiry; verify migration, invite creation, and key-disposal tests.
- [x] 2.4 Publish invite hashes and expiry only to the designated lighthouse before an invite URL is returned, and publish deletion there on revocation, expiry, and successful enrollment; verify other lighthouses reject the hash and a successful enrollment publishes the initial host entry plus designated-lighthouse deletion.
- [x] 2.5 Add provider connection management: connect on demand, remain connected to each invitation's designated lighthouse while it is pending, reconnect to publish changes and renewals to all lighthouses, and return to idle when no work remains; verify with a live provider/lighthouse test.
- [x] 2.6 Add per-host encrypted state publication to every lighthouse with deltas during a live tunnel and a full per-host snapshot on every connection; verify network-wide changes publish every affected host, revocation deletes the entry, and invite records only include the target lighthouse's invites.
- [x] 2.7 Add provider-push renewal scheduling at the configured threshold, including reissuing expired certificates without an invite; verify the provider publishes a newer entry without receiving a host request.
- [x] 2.8 Add observed-activity ingestion from lighthouses, updating last-seen and applied revision while rejecting health payloads; verify the provider admin shows observed activity and no host health details.
- [x] 2.9 Document the publish-only model, on-demand tunnel lifecycle, invite relay, per-invite keys, renewal push, and observed activity in `docs/provider.md` and `docs/lighthouse.md`; verify documented commands and flows match the implementation.

## 3. Lighthouse host-facing control path

- [x] 3.1 Persist the latest-only cache, invite table, and latest host observations in the lighthouse instance state with atomic writes and restart recovery; verify entries, invites, and observations survive restart.
- [x] 3.2 Apply update envelopes atomically with provider/network binding checks, revision ordering, equal-revision state-ID conflict rejection, and no history retention; verify malformed or mismatched updates leave the previous cache unchanged.
- [x] 3.3 Implement preamble parsing, signature verification, timestamp skew, and nonce replay protection for `enroll` and `state`; verify valid, stale, replayed, missing, and wrong-audience cases.
- [x] 3.4 Serve `state` connections only for devices with a current cache entry, and store the observation without exposing state contents; verify unknown and revoked devices are refused.
- [x] 3.5 Implement `enroll` admission by invite hash and relay the opaque encrypted acceptance over a provider stream, returning the encrypted response to the host; verify concurrent enrollments use independent streams and the payload is never parsed.
- [x] 3.6 Refuse enrollment while the provider is not connected, while continuing to serve cached state; verify cache reads succeed offline and enrollment returns unavailable without consuming the invite.
- [x] 3.7 Store invite hashes and expiry, reject expired hashes on every admission, sweep expired entries, and remove invites only on provider-confirmed deletion; verify expiry, rejection, explicit deletion, and successful-enrollment paths.
- [x] 3.8 Report observed state-fetch activity to the provider, batching while the provider is disconnected, with no Nebula health details; verify last-seen and applied revision reach the provider after reconnect.
- [x] 3.9 Remove the raw provider forwarding path and the old transfer compatibility behavior; verify the transfer port has no provider-TLS or provider-API path.
- [x] 3.10 Document host authentication, cache storage, invite relay, offline serving, observation reporting, and the removal of the provider device path in `docs/lighthouse.md` and `docs/integration-tests.md`; verify the documented scenarios match the implemented tests.

## 4. Agent cache-only reconciliation

- [x] 4.1 Add `enroll` and `state` preamble generation to the agent, including the invite hash on enrollment; verify canonical bytes and signatures in unit tests.
- [x] 4.2 Encrypt the invitation acceptance to the invite's one-time public key and send it only through the designated lighthouse endpoint; verify the agent never contacts the provider, does not fail over during enrollment, and the provider decrypts the acceptance.
- [x] 4.3 Add a cache-fetch client that retrieves the framed revision, state ID, and ciphertext, with endpoint failover and cache-miss handling; verify endpoint failover tests.
- [x] 4.4 Verify the provider signature, provider/network/host/device binding, revision, and state ID, then decrypt with the matching Nebula key; verify tampered, misbound, wrong-key, and wrong-state-ID blobs are rejected.
- [x] 4.5 Change periodic sync to cache-only retrieval and atomic application of newer revisions; remove the provider state, renewal, and health request paths and verify none remain reachable.
- [x] 4.6 Apply provider-pushed renewals from the cache using the existing reload or restart rules, keep detailed health local for `fn status`, and recover the initial state after a lost enrollment response; verify renewal application, local status, and recovery tests.
- [x] 4.7 Store the provider control-plane signing key in the agent trust anchor and use it for every cached-state verification; verify an unknown signer and control-plane rotation are rejected.
- [x] 4.8 Document cache-only sync, invite acceptance encryption, provider-pushed renewal, local health, and the removed provider path in `docs/agent.md` and `docs/api-v1.md`; verify documented flows and examples match the tests.

## 5. Integration and compatibility

- [x] 5.1 Add in-process integration coverage proving the provider has no device listener, the host never connects to the provider, and an unauthorized device is refused before cache access or relay; verify with `go test ./internal/integration -count=1`.
- [x] 5.2 Add integration coverage for single-lighthouse invite scoping, per-invite key generation, encrypted acceptance relay, lighthouse opacity, successful initial-state publication, invite deletion, rejection without a host entry, and no enrollment failover to another lighthouse; verify through the real provider/lighthouse path.
- [x] 5.3 Add integration coverage for offline cache reads, enrollment refusal while the provider is disconnected, provider reconnect resync, and observed last-seen/revision ingestion; verify the host and provider states converge.
- [x] 5.4 Add integration coverage for provider-push renewal, expired-certificate recovery, revocation deleting an entry and updating the blocklist, and delta/snapshot convergence; verify the agent applies newer revisions without any provider request.
- [x] 5.5 Add the new scenarios to `docs/integration-tests.md` and replace the old provider-device-API suite descriptions; verify `go test ./docs` passes.
- [x] 5.6 Run `make test`, `make vet`, and `make test-e2e-docker`; verify the full suite and multi-container topology pass without a provider device port.

## Workflow follow-up

- Archive the change after the project review requirements are satisfied.
- Verify the archived specs and examples.
