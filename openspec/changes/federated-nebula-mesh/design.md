# Design

## Context

See `proposal.md` for motivation. This is a greenfield project with no existing code or data. The design is shaped by several Nebula and product constraints:

- One Nebula process serves one network configuration. Multi-network means multiple instances on one device.
- A Nebula certificate binds a name, overlay addresses, groups, a public key, and an expiry. Changing addresses requires a restart; most other certificate changes can be hot-reloaded.
- Host private keys must stay on the device. The provider only needs public keys to re-sign certificates.
- Automatic host renewal requires the provider's CA key to be available online. Encrypting it at rest does not protect against a compromised running provider.
- Phones have no agent; mobile is deferred, and the official app can generate keys and import a certificate later.
- v1 targets Linux with systemd. The agent runs as root or with the capabilities needed to manage TUN devices and signal Nebula.
- Federation has no central allocator, directory, or provider-to-provider protocol. Every coordination problem must be solved by the provider, the agent, or the invite.

## Goals / Non-Goals

**Goals:**

- Let a person run a provider with one small deployment and invite friends with a link.
- Let one device join several independent providers at once with isolated certificates, addresses, and Nebula instances.
- Keep device exposure under the device owner's control even when the network is administered by someone else.
- Make host certificate renewal automatic and recoverable, including after a long offline period.
- Support dual-stack networking from the start so independent networks do not need a shared address registry.
- Keep the provider replaceable: an agent should keep working with last-known-good state when a provider disappears.

**Non-Goals:**

- A global directory, account system, dashboard, or identity provider.
- Provider-to-provider APIs or cross-network routing.
- Central firewall enforcement across members' devices.
- macOS, Windows, or mobile agents in v1.
- Subnet routers, exit nodes, relay automation, or HA control planes in v1.
- Protecting a device from a compromised provider beyond the scoped authority described below.

## Decisions

### D1. Federated providers, with the agent as the only bridge

Each provider is an independent deployment with its own CA, networks, lighthouses, database, and administrator. Providers never talk to each other. A device joins each provider directly, and the agent is the only component that knows about multiple memberships.

**Why:** this is the requested social model. It avoids a central service and lets each friend own their network. It also means one provider's outage or compromise cannot take down another.

**Alternatives considered:**

- A single central control plane with many networks. Simpler, but it recreates the central authority the project is trying to avoid.
- A hosted managed service. Less work, but vendor-dependent and not federated.
- Provider-to-provider federation for discovery or revocation. Rejected for v1: it adds trust relationships between servers and a protocol surface that the agent can solve more simply.

### D2. Split authority: provider owns identity, device owns exposure

The provider controls the network-scoped facts: CA, host certificate, overlay addresses, groups, lighthouses, blocklist, and certificate expiry. The device controls local facts: TUN device, listen port, file paths, logging, unsafe routes, DNS, and the firewall rules that decide what the device exposes.

**Why:** in a federated model, joining a network must not give its administrator control of the device. The destination device's firewall is what makes a service reachable. If the provider could write firewall rules, a malicious provider could expose any service bound to the host. Keeping exposure local gives a clean separation of powers and a defensible answer to "what can the network admin do to my machine?"

**Consequences:**

- The provider cannot enforce a network-wide inbound policy. That is intentional; enforcement is per destination.
- The provider can still define groups and assign the device to them. That affects what the device can reach on other members, not what the device exposes.
- The provider can still see metadata and define lighthouses. Joining a network means trusting its administrator to that extent.
- Exposure hints are advisory. The agent stores them but never applies them without an explicit local action.

**Alternatives considered:**

- Provider-owned firewall. Easier for network-wide policy, unacceptable for device autonomy.
- Hybrid approval flow for every policy change. More UX and state; deferred until there is a concrete need.

### D3. Dual-stack certificate v2 with random prefixes

Every network gets a random IPv6 ULA prefix and a random IPv4 prefix at creation. Host certificates use Nebula certificate version 2 and can contain one address from each prefix, or only IPv6 when IPv4 conflicts.

**Why:** federation has no central address registry. A fixed default such as `10.42.0.0/24` would collide as soon as a device joins two networks. A random IPv6 ULA gives effectively unique addressing; IPv4 is kept for compatibility with services that only bind IPv4.

**Address handling:**

- The agent validates every certificate and lighthouse address against the prefixes the provider declared.
- Before applying a membership, the agent compares its prefixes with all other memberships and with the local route table. A conflict is a hard failure for that membership, with a report naming the conflicting prefix and owner.
- If the device reports an IPv4 conflict during enrollment, the provider can issue an IPv6-only certificate. Nebula has no per-address route disable, so reissuing is the clean fallback.
- Renumbering an existing network means reissuing every certificate and restarting every instance. It is cheap before devices join and expensive afterward; providers should generate thoughtfully at creation time.

**Alternatives considered:**

- Fixed `10.42.0.0/24` per network. Rejected: guaranteed collisions.
- IPv4-only with random `/24`. Simpler and compatible, but home-LAN collisions and birthday collisions become likely as the social graph grows.
- IPv6-only. Cleanest addressing, but too many services and users still assume IPv4.
- Network namespaces or VRFs to tolerate overlapping prefixes. Rejected for v1: high operational complexity and poor fit for a friend-facing tool.

### D4. One device key, audience-bound request signatures

The agent generates one Ed25519 device key and registers the public key with each provider it joins. Every provider request is signed over the provider origin, HTTP method, path, body hash, and timestamp. Providers reject invalid, stale, or cross-provider replay.

**Why:** this avoids long-lived bearer secrets and gives each provider a stable device identity without a global account. Binding the signature to the provider origin prevents a malicious or compromised provider from replaying a signature against another provider.

**Consequences:**

- A device compromise exposes all memberships, because all Nebula private keys and the device key live on the device. That is inherent; short certificate lifetimes and per-provider revocation limit the window.
- A provider sees the same device public key across the networks it hosts. This is acceptable for v1. Per-provider device keys are a privacy option if unlinkability across providers becomes important.
- The device key is separate from the Nebula key. The provider never receives either private key.

**Alternatives considered:**

- Bearer tokens per provider. Simpler, but secrets are easier to leak and harder to rotate safely.
- Using the Nebula key for request signing. Couples the network identity to the control-plane identity and complicates key rotation.

### D5. Typed, revisioned state; the agent renders the final configuration

Providers return a typed state document, not raw Nebula YAML. The document contains only network-scoped fields. The agent adds local fields, validates everything, and renders the final Nebula configuration.

```yaml
# provider -> agent, network-scoped
network: family
provider_id: pr_...
provider_name: Alice
allowed_cidrs: [fd12:3456:789a::/64, 10.73.14.0/24]
groups_catalog: [admin, friends, family]
membership:
  host_id: host_...
  overlay_ips: [fd12:3456:789a::5/64, 10.73.14.5/24]
  groups: [friends, admin]
  cert_pem: ...
  ca_bundle_pem: ...
  blocklist: [...]
lighthouses:
  - { overlay_ip: fd12:3456:789a::1, underlay: alice.example:4242 }
  - { overlay_ip: 10.73.14.1, underlay: alice.example:4242 }
revision: 42
```

```yaml
# agent-owned local fields
tun: { dev: fn0 }
listen: { port: 0 }
pki: { ca: ..., cert: ..., key: ... }
logging: { ... }
firewall: { ... }   # rendered from the local exposure policy
```

**Why:** a typed schema lets the agent enforce the authority boundary mechanically. The agent rejects unknown fields and any attempt to set paths, ports, TUN devices, DNS, unsafe routes, hooks, or firewall rules. It validates certificate addresses and lighthouse addresses against `allowed_cidrs`. This is safer than accepting raw YAML and trying to sanitize it.

**Revision handling:** every state carries a monotonically increasing revision. The agent ignores older revisions and applies newer ones only after validation. This makes polling idempotent and protects against out-of-order responses.

**Alternatives considered:**

- Server-rendered full Nebula config. Simpler server, but it leaks local decisions to the provider and makes the authority boundary hard to enforce.
- Raw YAML with a deny list. Brittle; new Nebula options could bypass the list.

### D6. One Nebula instance per membership under systemd

Each membership gets:

| Local resource | Allocation |
|---|---|
| TUN device | `fn0`, `fn1`, ... assigned by the agent |
| Listen port | `0` for clients; fixed for lighthouses |
| Config directory | `/etc/friendsnet/nebula/<provider>-<network>/` |
| Cert/key files | inside that directory, mode `0600` |
| Service | `friendsnet-nebula@<provider>-<network>.service` |
| State | `/var/lib/friendsnet/memberships/<provider>-<network>/` |

The agent writes files, validates with `nebula -test`, swaps atomically, and signals the instance. It does not own the Nebula process; systemd does. If the agent dies, tunnels stay up. If one instance fails, the others are unaffected.

**Why:** systemd gives process supervision, restart policy, and journal integration for free. A single agent as the parent of all Nebula processes would make the agent a single point of failure for every tunnel. A template unit also makes the per-membership lifecycle visible to the operator.

**Alternatives considered:**

- The agent spawns and supervises Nebula children. More portable, but worse failure isolation and more code.
- One systemd unit per network generated dynamically. A template unit is simpler and standard.
- Running Nebula in containers. Adds a container runtime and makes TUN/network integration heavier on client devices.

### D7. Device-owned exposure, rendered per membership

The local source of truth is `/etc/friendsnet/expose.yaml` (edited by CLI or hand). Each entry names a membership, a service, a port, a protocol, and allowed groups and/or hosts. The agent validates the entry against the membership's group catalog and known host list, then renders inbound rules for that membership only.

```yaml
expose:
  - network: alice/family
    service: ssh
    port: 22
    proto: tcp
    allow: [admin]
  - network: alice/family
    service: syncthing
    port: 22000
    proto: tcp
    allow: [friends]
  - network: bob/lab
    service: grafana
    port: 3000
    proto: tcp
    allow: [lab]
```

Rendered baseline for every membership:

```yaml
firewall:
  inbound_action: drop
  outbound_action: drop
  outbound:
    - { port: any, proto: any, host: any }
  inbound:
    - { port: any, proto: icmp, host: any }
```

Then append one or more inbound rules per exposure. Group rules use `group`/`groups`; host rules use `host` and are rendered one rule per host. Nebula rule matching is OR across host, group, groups, and cidr, so the exposure model exposes them as alternatives rather than trying to express AND across different fields.

**Why:** this keeps the user-facing model small and makes the generated policy predictable. It also guarantees that a provider cannot add rules and that a rule for one membership never appears in another.

**Guardrails:**

- Fixed local paths; no provider-supplied path, TUN, port, DNS, unsafe route, or hook.
- Optional local deny list for ports that must never be exposed, and an optional allow list for ports that may be exposed.
- Warn if IP forwarding is enabled on a client, because a device in multiple networks could otherwise forward between them.
- Report effective rules back to the owner; expose only the relevant membership's rules to each provider.

**Alternatives considered:**

- Raw Nebula firewall editing. Maximum flexibility, too easy to misconfigure and too easy to leak across networks.
- Provider-supplied policy with local approval. Deferred; it adds an approval state machine for a problem the device-owned model already solves.

### D8. Certificate lifecycle: renew early, reload hot, rotate CA in stages

**Host renewal:**

- Default lifetime: 90 days.
- Renewal threshold: 50 percent remaining (45 days).
- The provider re-signs the same public key with the same name, addresses, and groups unless an administrator changed them.
- `NotBefore` is set slightly in the past to tolerate clock skew; `NotAfter` is capped by the CA expiry.
- The agent stages the new certificate, validates the config, replaces the files, and sends `SIGHUP`. Existing tunnels survive when the networks and curve are unchanged.
- If the certificate's addresses or curve change, the agent restarts the instance and reports the interruption.

**Expiry recovery:** the device API key is independent of the Nebula certificate. An expired host certificate does not require a new invite; the provider can reissue to an authenticated device. This covers laptops that were offline longer than the certificate lifetime.

**CA rotation:**

1. Generate a successor CA.
2. Distribute a trust bundle containing the old and new CA to every host.
3. Sign renewed host certificates with the successor.
4. Retire the old CA only when no live host certificate depends on it, or when it expires.

Nebula has no intermediate CA chaining in `nebula-cert`; CAs are roots. Rotation is therefore a trust-bundle rollover, not a chain. The provider tracks which CA signed each host certificate and blocks premature retirement. The trust bundle is limited to the active and predecessor CA in v1; deeper histories are not supported.

**Revocation:**

- Revoking a host adds its certificate fingerprint to that network's blocklist.
- The blocklist is not distributed by lighthouses; the agent writes it into the membership's instance.
- Other memberships keep their own blocklists and are unaffected.
- There is no central kill switch. A lost device must be revoked at every provider it joined, or the certificates expire.

**Alternatives considered:**

- Long-lived certificates to avoid renewal. Weaker revocation and a worse compromise window.
- Server-held host private keys to simplify reissuance. Rejected: violates key custody.
- Automatic CA rotation in v1. Deferred; manual rotation with a trust bundle is enough for the first release.

### D9. Provider implementation: Go, SQLite, embedded Nebula certificate library

The provider and agent are Go binaries. The provider uses SQLite with WAL, embedded migrations, `net/http` with a small router, and server-rendered HTML with htmx for the admin UI. Certificate operations use Nebula's cert package directly rather than shelling out to `nebula-cert`.

**Why:**

- One static binary per component, easy to cross-compile and package.
- Embedding the cert package allows precise control over certificate version, validity, `NotBefore`, groups, addresses, and CA key encryption.
- SQLite keeps deployment to one VM and one file; WAL gives adequate concurrency for a friend-scale service.
- Server-rendered HTML avoids a separate frontend build and works for a small admin UI.

**CA key storage:** CA private keys are encrypted at rest with a master key supplied at startup from a systemd credential or environment. The master key is not stored in the database. The provider decrypts the CA key into memory to sign; a database-only leak does not yield a usable CA key. HSM/PKCS11 support is a later hardening option.

**Data model (initial):**

```text
networks(id, name, prefix_v4, prefix_v6, groups_json, lighthouse_json, created_at)
cas(id, network_id, cert_pem, key_enc, fingerprint, not_after, predecessor_id, status)
devices(id, api_pubkey, name, os, arch, agent_version, created_at, last_seen)
hosts(id, network_id, device_id, name, nebula_pubkey, cert_pem, groups_json, addresses_json,
      ca_id, revoked_at, cert_not_after, applied_revision, health_json)
invites(id, network_id, token_hash, expires_at, proposed_name, proposed_groups_json,
        used_at, used_by_host_id)
audit(id, actor, action, target, at, details_json)
```

**Alternatives considered:**

- A dynamic language for faster iteration. Go wins on single-binary deployment, cross-compilation, and access to Nebula's cert package.
- Postgres. Unnecessary for a friend-scale provider and adds an operational dependency.
- A SPA frontend. More build and deployment complexity for a small admin surface.

### D10. Provider deployment and lighthouse bootstrap

The provider ships as a Docker Compose stack: `fnd`, Caddy for TLS, and one Nebula lighthouse container per network. A single-binary systemd deployment is also supported.

- Caddy terminates TLS and proxies to `fnd` on loopback.
- `fnd` binds loopback by default and refuses cleartext on a public address unless explicitly overridden.
- The lighthouse is a separate Nebula instance per network with a fixed UDP port, `am_lighthouse: true`, and `tun.disabled: true`. It is discovery only and exposes no overlay services.
- The provider generates a lighthouse configuration and certificate at network creation. The operator deploys it with the generated Compose service or unit.
- Provider reachability requires public HTTPS; a network creator without a public IP cannot host a lighthouse for others. Joiners do not need a public endpoint.

**Why:** a friend who creates a network should be able to run it on one small VPS. Keeping the lighthouse separate from `fnd` avoids coupling the control plane's availability to the data plane's rendezvous point, and makes it possible to move one without the other.

**Alternatives considered:**

- Embedding the lighthouse in `fnd`. Simpler deployment, worse failure isolation and port management.
- A hosted lighthouse service. Useful later, but out of scope for a self-hosted federated v1.
- Requiring every friend to run a provider. Not necessary: joining only needs the agent.

## Risks / Trade-offs

- **Provider compromise can mint certificates for its network.** → Per-network CA, encrypted key at rest, minimal public surface, audit, and a documented trust boundary. A compromised provider cannot issue for other networks or control device exposure.
- **Device compromise exposes every membership.** → Short certificate lifetimes, per-provider revocation, and a future `fn revoke-all` flow. There is no central kill switch by design.
- **Address collisions across independent providers.** → Random dual-stack prefixes, agent-side conflict detection, IPv6-only fallback, and renumbering before devices join.
- **Renumbering after joins is disruptive.** → Generate prefixes carefully at network creation; report conflicts during enrollment rather than after.
- **Provider requires public HTTPS and a public lighthouse UDP endpoint.** → Document the VPS requirement; joiners remain client-only. A hosted lighthouse option can come later.
- **Lighthouse is a single point of discovery.** → One per network in v1; multiple lighthouses and relays are later work. Existing tunnels may survive a lighthouse outage, but new handshakes may not.
- **Automatic renewal requires the CA key online.** → Master-key encryption protects backups, not a running compromise. Per-network CAs and a small provider reduce blast radius; HSM support is a later option.
- **Mobile has no automatic rotation.** → Mobile is deferred. When added, the official app's certificate replacement flow is manual and reminder-driven.
- **Agent runs with elevated privileges.** → systemd hardening, fixed paths, capability bounding, no provider-supplied hooks, and validation before apply.
- **A bad config could break a tunnel.** → `nebula -test`, staged files, last-known-good rollback, and health checks.
- **Provider display names are not unique.** → The agent identifies providers by provider ID and CA fingerprint; names are display-only.
- **A provider may disappear permanently.** → Existing tunnels continue until certificate expiry; the agent keeps state and reports the outage. The owner can leave and rejoin elsewhere.
- **Nebula version drift across providers.** → Pin a minimum supported Nebula version, expose an API version, and reject incompatible agents with an actionable error.
- **Linux-only assumptions leak into the design.** → Keep the agent's state and exposure models platform-neutral, with a Linux instance manager for v1 and a defined seam for later platforms.

## Migration Plan

This is a greenfield deployment; there is no data to migrate.

1. Build `fnd` and `fn`; run the two-provider acceptance test locally with network namespaces or containers.
2. Deploy `fnd` and Caddy on a VPS; initialize the provider; create a network and a lighthouse.
3. Deploy the lighthouse; verify discovery with two enrolled devices.
4. Enroll a second device; verify exposure isolation and renewal.
5. Add a second provider; verify one agent joins both, rotates one independently, and revokes one without affecting the other.
6. Roll out to friends with invite links and the Linux package.

Rollback for a provider deployment is stopping the stack and restoring the SQLite database plus the master key. There is no in-place upgrade path yet; releases should include a schema migration and a documented backup step. For a client, `fn leave` removes one membership; uninstalling the agent stops and removes all instances.

## Open Questions

- Exact default invite TTL and certificate lifetime values; both are configurable and do not change the approach.
- Whether the provider's admin UI starts with password plus TOTP or adds OIDC before the first external user.
- Whether the lighthouse runs as a Compose service managed alongside `fnd` or as a separately generated unit by default.
- Notification transport for expiry and offline warnings (email, webhook, or both).
- The precise API version negotiation window and minimum supported agent version.
- Whether per-provider device keys are worth the unlinkability benefit once there are more than a few providers.
