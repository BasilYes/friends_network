# Design

## Context

The current implementation is single-binding by construction: `lighthouse.State` has one `Provider`, one `Provisioned` flag, one cache, one `nebula/` directory, and one child process. `handleClaim` rejects any claim once `state.Provider` is set, and `fnl init` / `fnl revoke` mint claim codes automatically. The provider uses the lighthouse instance ID as its `lighthouses.id` primary key, so the same provider cannot register one lighthouse for two networks.

The public contract already expects more: `lighthouse-transfer` says a lighthouse may serve multiple providers, each with a distinct transfer port and Nebula instance. The archived `2026-12-09-federated-nebula-mesh` design chose one lighthouse instance per network; this change reverses that choice.

See `proposal.md` for motivation and the specs for required behavior.

## Goals / Non-Goals

**Goals:**

- Make claim generation explicit and operator-driven.
- Make a valid claim complete without a second approval step, while keeping an opt-in approval mode.
- Represent each provider/network association as an independent binding with its own ports, Nebula process, cache, and tunnel.
- Keep the existing wire identity and host-authentication contract stable.
- Preserve one-binding deployments through automatic state migration.

**Non-Goals:**

- No new external services, databases, or public provider listener.
- No change to the host-authentication preamble or agent state schema.
- No per-binding lighthouse identity key; one instance identity and one Nebula keypair are reused.
- No provider-to-lighthouse push of exposure rules or local paths.
- No automatic claim-code generation anywhere, including container first run.

## Decisions

### 1. Binding model in lighthouse state

Add `State.Bindings []*ProviderBinding`. Each binding owns:

```text
ID, ProviderID/Name, NetworkID/Name, ControlPlaneFingerprint
TransferPort, TransferAddress, UDPPort
ApprovedAt, ClaimID
Provisioned, LastProvision
Cache (entries, invites, observations)
```

The instance-level claim code stays in `State.ClaimCodeHash` / `ClaimCodeExpiry`. Only one code is active at a time; minting a new code rotates it. `ClaimReady` becomes `hash != "" && now < expiry`, independent of whether bindings exist, so an operator can invite a second network.

Legacy state is migrated on `Open`:

- `Provider` becomes one binding with `ID = InstanceID` (the legacy provider registration ID), `UDPPort = config.udp_port`, `Provisioned`, `LastProvision`, and `Cache`.
- The old `nebula/` files move under a stable per-binding directory (`nebula/<binding>/`).
- Legacy fields are cleared and the state is saved.

Alternative considered: keep a single `Provider` and add a separate overlay map. Rejected because every cache, tunnel, listener, and Nebula process would need a second parallel map.

### 2. Keep `lighthouse_id` as the instance ID on the wire

The provider gets a local `lighthouses.id` plus a new `lighthouses.instance_id`. Existing rows backfill `instance_id = id`; new claims use `id = newID("lh")` and `instance_id = claim.LighthouseID`.

- `TransferEndpoint.LighthouseID`, `State.Lighthouses[].ID`, `LighthouseConfig.Lighthouses[].ID`, and host-auth audiences keep using the instance ID.
- Provider tunnel management, invite foreign keys, admin commands, and revocation use the local registration ID.
- Relay validation checks `hdr.LighthouseID == registration.InstanceID` and `inv.LighthouseID == registration.ID`.

Alternative considered: use a per-binding ID as `lighthouse_id` on the wire. Rejected because it changes the host-auth audience, invite payloads, and agent state semantics, and would break older providers decoding strict claim responses.

### 3. Claim flow

- `fnl init`: keys and TLS certificate only. No code, no URL.
- `fnl claim code [--ttl 1h]`: the only generator. It rotates the active code, stores only its hash and expiry, prints the URL and expiry once.
- `fnl revoke`: removes a binding; never mints a code.
- Container entrypoint: initializes and serves; logs the manual command. It never mints a code.
- `fnl serve` logs guidance when there is no binding and no active code, and when a code expires.

Claim handling:

```text
validate TLS peer, API version, code hash, expiry
lock
  reject if the network ID is already bound
  require approval?
    yes -> queue pending, wait for accept/reject
    no  -> create binding atomically
  allocate transfer port from transfer_port_start..end
  allocate UDP port from udp_port_start..end
  persist binding, clear claim code
unlock
start transfer listener; return binding endpoint, underlay, UDP port
```

The duplicate rule is by **network ID**, not just provider+network. A network belongs to one provider; binding it twice on one lighthouse would create two competing caches for the same network.

Approval mode adds `claim_require_approval` (bool, default `false`). Existing configs decode to false. Pending claims carry a result channel so an approval failure returns the real error instead of a timeout.

### 4. Tunnel routing

The provider opens the existing CONNECT tunnel with an `X-Friendsnet-Network` request header (HTTP/2 CONNECT requests carry no query string); the lighthouse also accepts a `network_id` query parameter. The lighthouse resolves the binding by peer certificate fingerprint and network ID, then passes that binding into the control handler. A missing selector is accepted only when exactly one binding matches the certificate, preserving old-provider behavior.

The transfer listener also carries its binding. Host authentication, cache reads, enrollment relay, and observation reporting use the listener's binding rather than a global lookup.

### 5. UDP allocation and per-binding Nebula

Add `udp_port_start` / `udp_port_end` to `lighthouse.Config`:

- New installs default to `6001-6016` (inclusive), configurable.
- Existing configs with only `udp_port` migrate to a single-port range (`start = end = udp_port`) until widened.
- `fnl init` gains `--udp-port-start` / `--udp-port-end`; `--udp-port` remains as a deprecated alias that sets a single port.
- Docker gains `FNL_UDP_PORT_START` / `FNL_UDP_PORT_END`; `FNL_UDP_PORT` remains as a single-port alias.

Each binding gets a UDP port from the range. The claim response returns it, the provider stores it, and the provisioned configuration carries it back as `ListenPort`. The lighthouse validates that the provisioned listen port matches the binding.

Per-binding Nebula layout:

```text
<dir>/nebula/<binding>/{config.yml,ca.crt,host.crt,host.key,blocklist.txt}
```

`nebula_start_command`, `nebula_reload_command`, and `nebula_stop_command` run once per binding with `FNL_INSTANCE`, `FNL_DIR`, `FNL_BINDING`, `FNL_NETWORK`, and `FNL_CONFIG`. Child supervisors are keyed by binding. The instance keeps one Nebula keypair; each network signs a certificate for the same public key with its own CA and overlay addresses. Reusing the key adds no meaningful isolation because one process holds all network keys.

Alternative considered: one Nebula process with multiple CAs. Rejected because Nebula uses one CA/cert pair per process.

### 6. Operator commands and admin surface

```text
fnl claim code [--ttl 1h]
fnl claim ls
fnl claim accept <claim>
fnl claim reject <claim>
fnl revoke [--id <binding>] [--network <name>] [--all]
fnl status
```

- `fnl claim-code` is removed immediately.
- Bare `fnl revoke` is allowed only when one binding exists; otherwise the operator must name a binding or `--all`.
- `fnl status` lists each binding's IDs, provider/network, transfer port, UDP port, tunnel state, and provisioning state; when none exist, it prints the claim-code guidance.
- Admin routes: `/claim-code?ttl=<duration>` returns URL and expiry; `/revoke?id=...&network=...&all=1` targets bindings; `/claims` and accept/reject remain for approval mode.

### 7. Provider changes

- Migration adds `instance_id`, backfills `instance_id = id`, and adds a unique index on `(network_id, instance_id)`.
- `LighthouseRecord` gains `InstanceID`; `ClaimLighthouse` stores a local `ID` and the returned instance ID.
- `TransferEndpoints` returns `l.instance_id` as the wire ID; `BuildState` and `lighthouseConfig` use `InstanceID`.
- `CreateInvite` matches the designated endpoint by `target.InstanceID`; invite rows keep the local registration ID for the foreign key.
- `dialProviderTunnel` appends the network ID; `handleInviteRelay` receives the registration and validates both IDs.
- `fnd lighthouse ls` shows both the local registration ID and the instance ID; `revoke --id` stays based on the local ID.

### 8. Docker and deployment

Compose publishes the claim TCP port, the transfer TCP range, and the UDP range. The entrypoint initializes without a claim URL and logs:

```text
No claim URL generated. Run:
  docker compose exec lighthouse fnl claim code
```

The health check and non-root behavior are unchanged. Operators must open the transfer and UDP ranges in the host firewall.

## Risks / Trade-offs

- **Auto-accept turns the claim URL into a bearer capability.** → Manual minting, single use, short TTL, TLS pinning, provider mTLS, opt-in approval, and binding-scoped revocation.
- **A leaked URL binds the first provider that uses it.** → The operator mints codes on demand, can keep the TTL short, and can revoke the binding. Approval mode remains available for high-value networks.
- **Same provider, multiple networks on one lighthouse.** → Route tunnels by network and reject unknown networks; the certificate only selects bindings owned by that provider.
- **UDP range exhaustion or a port already in use.** → Configurable range, clear allocation errors, and provisioning-time validation. 6001-6016 supports the expected number of networks without a wide firewall opening.
- **Provider schema rollback.** → After a new registration stores `id != instance_id`, an old provider binary would advertise the local ID as the wire audience. Rollback requires restoring the provider database backup; document this.
- **Lighthouse state format rollback.** → An old binary cannot read `bindings`. Rollback requires restoring the state backup; document this.
- **Per-binding child processes increase resource use.** → Each binding is explicit and revocable; status shows every binding; operators can size the host and ranges.
- **Log guidance can become noisy.** → Log at startup, when a code expires, and on explicit status; do not log on every claim check.
- **Transfer and UDP ranges widen the firewall surface.** → Publish only the configured ranges; admin remains loopback-only.

## Migration Plan

1. Provider: add `instance_id`, backfill from `id`, add the unique index, and switch wire/state/config builders to `InstanceID`.
2. Lighthouse: on `Open`, migrate the legacy provider, cache, and `nebula/` files into one binding; save the new state.
3. Add the UDP range configuration; existing `udp_port` values become single-port ranges until widened.
4. Switch CLI and admin routes; remove `fnl claim-code`; add `fnl claim code` and revoke targeting.
5. Update Compose, docs, smoke tests, and e2e scripts.
6. Deploy order: either component can be upgraded first.
   - Old provider + new lighthouse: the new lighthouse returns the instance ID, auto-accepts, and routes the no-network tunnel to the single matching binding.
   - New provider + old lighthouse: the old lighthouse ignores `network_id`, returns the instance ID, and the provider stores a local ID plus that instance ID.
   - New + new: full multi-network behavior.
7. Rollback: restore the provider database and lighthouse state from backup. The new binaries are not backward-compatible with new-format state or registrations whose local ID differs from the instance ID.

## Open Questions

None.
