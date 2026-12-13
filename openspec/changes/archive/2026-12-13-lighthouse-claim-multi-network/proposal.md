# Proposal

## Why

Lighthouse connection is over-specified: a claim URL is minted automatically at initialization and revocation, the operator must confirm every claim, and one lighthouse can only serve one provider/network. Operators want an explicit, on-demand invitation, a claim that completes without a second approval step, and one public lighthouse that can host several networks at once.

## What Changes

- **BREAKING** `fnl init` no longer generates a claim code or prints a claim URL. It creates only the instance identity, Nebula key, and claim TLS certificate.
- **BREAKING** `fnl revoke` no longer mints a replacement claim URL. It removes the selected binding and tells the operator to run `fnl claim code`.
- Add `fnl claim code [--ttl]` as the only way to mint a claim URL. The default TTL is one hour; the URL is single use and expires at the recorded time.
- Group claim commands under `fnl claim`: `fnl claim code`, `fnl claim ls`, `fnl claim accept`, `fnl claim reject`. Remove `fnl claim-code` immediately.
- Auto-accept a valid claim by default. Add opt-in `claim_require_approval` to keep the pending-claim accept/reject flow.
- Allow one lighthouse instance to serve multiple providers/networks. Each binding gets its own transfer port, UDP port, Nebula process and configuration directory, state cache, invite table, observations, and tunnel.
- Allocate UDP ports from 6001 through 6016 (configurable range) and return the assigned port in the claim response.
- Route provider tunnels by network so the same provider can hold bindings for several networks on one lighthouse instance.
- Keep `lighthouse_id` on the wire as the lighthouse instance ID. Give the provider a local registration ID plus a stored instance ID so one lighthouse instance can be registered once per network.
- Revoke one binding with `fnl revoke --id <binding>` or `fnl revoke --network <name>`; allow `--all`.
- Log actionable guidance in `fnl serve` and the container entrypoint when no provider is configured, including the Docker command to run `fnl claim code`.
- Update the provider schema, CLI messages, specs, docs, Compose port contract, smoke tests, and end-to-end tests for the new claim and multi-binding model.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `lighthouse-enrollment`: manual claim generation and expiry, auto-accept with opt-in approval, multiple bindings per lighthouse, targeted revocation, per-binding Nebula supervision.
- `lighthouse-transfer`: per-binding transfer ports, tunnel routing by network, multiple networks and providers on one instance, binding-scoped revocation.
- `lighthouse-state-cache`: per-binding cache, invite table, observations, and updates; no cross-binding visibility.
- `lighthouse-container`: first-run no longer prints a URL, logs guidance to run `fnl claim code`, manual claim URL retrieval, transfer and UDP port ranges.
- `provider-control-plane`: one lighthouse instance can be registered for multiple networks, provider-local registration IDs with stable instance IDs, auto-accepted claims, per-registration tunnels.

## Impact

- `cmd/fnl`: claim command tree, init/revoke output, status output, log guidance.
- `cmd/fnd`: claim message and possibly status output for local registration IDs.
- `internal/lighthouse`: state model, claim handler, admin routes, transfer listeners, tunnel routing, per-binding cache, Nebula configuration directories, child supervisors, UDP allocation, revocation.
- `internal/provider`: `lighthouses.instance_id` migration, `LighthouseRecord`, endpoints/state/config IDs, invite relay validation, tunnel dial with network routing.
- `internal/apiv1` / `docs/api-v1.md`: claim response underlay/UDP semantics and provider registration identity.
- `deploy/docker`, `deploy/systemd`, `scripts/*`, `docs/lighthouse.md`, `docs/lighthouse-docker.md`, `docs/provider.md`.
