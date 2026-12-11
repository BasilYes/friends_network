# Proposal

## Why

The provider currently has to be reachable through a lighthouse device API path, and every host poll is forwarded as provider TLS, so the provider carries both the control-plane listener and the periodic state load. The target model is simpler and stricter: the provider stays behind NAT with no device-facing listener, hosts speak only to the lighthouse, and the only host-originated content that reaches the provider is an encrypted invite acceptance.

The lighthouse should therefore become the host-facing control point: it authenticates hosts, serves provider-published encrypted state, relays invitation acceptance while the provider is connected, and lets the provider push renewals without any host request.

## What Changes

- Remove the provider device API/TLS path and the lighthouse's raw provider-stream forwarding. The provider has no inbound device listener; only its local administration interface remains.
- Make the provider a publisher. It dials each lighthouse outbound, connects on demand, publishes revisioned per-host encrypted state, receives relayed invite acceptances, and can disconnect when idle.
- Scope each invitation to exactly one lighthouse. The provider publishes that invite's hash only to the selected lighthouse, the invite URL carries only that transfer endpoint, and the provider keeps that tunnel connected while the invitation is pending. After enrollment, host state may still be published to every lighthouse for sync failover.
- Keep the existing latest-only, per-host cache: one provider-signed, host-encrypted blob per host plus metadata and the invite table. The provider sends deltas while connected and a full per-host resync on every connection; the lighthouse stores no history.
- Authenticate hosts at the lighthouse with a one-way signed preamble for `enroll` and `state` purposes. Hosts never open a provider connection.
- Use a one-time X25519 encryption key per invite. The invite carries the public key; the provider keeps the private key until the invite expires or is consumed; the host encrypts the invitation acceptance to it, so the lighthouse relays opaque bytes and never sees the raw token or device keys in clear text.
- Relay invite acceptance over the provider's outbound tunnel. The provider decrypts, validates the token and device keys, returns the initial encrypted host state or a rejection, and deletes the invite hash only after successful enrollment.
- Move certificate renewal to provider-push. The provider renews at the configured threshold and publishes the new encrypted state; the agent applies the newer cached revision without requesting renewal.
- Stop sending host health details to the provider. The lighthouse reports observed activity only, such as last successful state fetch time and applied revision, so the provider retains last-seen visibility without a host data path.
- **BREAKING**: the provider device API, signed provider state requests, and host provider-TLS path are removed. Agents and lighthouses must use the lighthouse-only protocol.

## Capabilities

### New Capabilities

- `lighthouse-state-cache`: the host-facing, latest-only cache of provider-signed and host-encrypted per-host state, host authentication, invite admission and relay, observed host activity, and cache serving while the provider is offline.

### Modified Capabilities

- `lighthouse-transfer`: the transfer port no longer forwards provider TLS; it serves host state and relays invitation acceptance, while the provider tunnel is a control/update channel.
- `agent-reconciliation`: agents fetch state only from the lighthouse cache, apply provider-pushed renewals, keep health local, and never send renewal or health requests to the provider.
- `enrollment`: invitation acceptance is encrypted with a one-time per-invite key and relayed through the lighthouse; successful enrollment publishes the initial host state.
- `provider-control-plane`: the provider becomes a publish-only, on-demand tunnel peer with an admin-only listener, per-invite encryption keys, provider-push renewals, and lighthouse-reported host activity.
- `certificate-lifecycle`: renewal changes from an agent request to provider-scheduled renewal and cache publication, including expired-certificate recovery without an agent request.

## Impact

- Provider: remove the device API listener and signed request authentication; change `internal/provider/server.go`, `lighthouse.go`, `enroll.go`, `invite.go`, `lifecycle.go`, and the store/migrations for per-invite encryption keys and the selected lighthouse.
- Lighthouse: replace raw stream forwarding with host authentication, cache reads, invite relay, observed-activity reporting, offline cache serving, and invite expiry.
- Agent: remove provider TLS/state requests and renewal requests; add lighthouse preambles, invite-accept encryption, cache verification/decryption, provider-push renewal application, and local-only health reporting.
- Wire types and docs: `internal/apiv1`, `docs/api-v1.md`, `docs/lighthouse.md`, `docs/agent.md`, `docs/provider.md`, `docs/certificate-lifecycle.md`, `docs/integration-tests.md`, and `docs/examples/`.
- Tests: rewrite transfer/enrollment integration coverage because the provider device API no longer exists; add invite relay, per-invite key, provider-push renewal, offline cache, observed activity, and unauthorized host coverage.
