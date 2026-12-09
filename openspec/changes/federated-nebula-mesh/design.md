# Design

## Context

See `proposal.md` for motivation. This is a greenfield project with no existing code or data. The design is shaped by several Nebula and product constraints:

- One Nebula process serves one network configuration. Multi-network means multiple instances on one device.
- A Nebula certificate binds a name, overlay addresses, groups, a public key, and an expiry. Changing addresses requires a restart; most other certificate changes can be hot-reloaded.
- Host private keys must stay on the device. The provider only needs public keys to re-sign certificates.
- Automatic host renewal requires the provider's CA key to be available online. Encrypting it at rest does not protect against a compromised running provider.
- Providers generally run at home, behind NAT, without a static IP. They cannot accept inbound control-plane connections.
- A public lighthouse can be the stable transfer point: providers connect outbound to it, devices connect to it, and it forwards control-plane streams and serves Nebula discovery.
- Because the provider cannot accept an inbound provisioning connection, lighthouse enrollment must start on the lighthouse side and complete with the provider connecting outbound.
- Phones have no agent; mobile is deferred, and the official app can generate keys and import a certificate later.
- v1 targets Linux with systemd. Agents run as root or with the capabilities needed to manage TUN devices and signal Nebula.
- Federation has no central allocator, directory, or provider-to-provider protocol. Every coordination problem must be solved by the provider, the lighthouse, the agent, or the invite.

## Goals / Non-Goals

**Goals:**

- Let a person run a provider from a home connection without a public IP, static address, or inbound firewall rule.
- Use a public lighthouse as the stable transfer point for control-plane traffic, without letting it read or forge that traffic.
- Enroll a lighthouse in reverse: the lighthouse starts and waits, then the provider connects outbound to claim it.
- Let one device join several independent providers at once with isolated certificates, addresses, transfer endpoints, and Nebula instances.
- Keep device exposure under the device owner's control even when the network is administered by someone else.
- Make host certificate renewal automatic and recoverable, including after a long offline period.
- Support dual-stack networking from the start so independent networks do not need a shared address registry.
- Keep the provider replaceable: an agent should keep working with last-known-good state when a provider disappears.

**Non-Goals:**

- A global directory, account system, dashboard, or identity provider.
- Provider-to-provider APIs or cross-network routing.
- Central firewall enforcement across members' devices.
- Nebula data-plane relay automation in v1. The lighthouse transfer in v1 is for control-plane traffic and discovery; overlay relays can come later.
- macOS, Windows, or mobile agents in v1.
- Subnet routers, exit nodes, or HA providers in v1.
- Protecting a device from a compromised provider beyond the scoped authority described below.

## Decisions

### D1. Federated providers with public transfer points

Each provider is an independent deployment with its own CA, networks, lighthouse registrations, database, and administrator. Providers never talk to each other. A provider may be private, behind NAT, and on a dynamic IP. It connects outbound to one or more public lighthouses, which provide stable transfer endpoints for devices and serve Nebula discovery for the provider's networks.

**Why:** the requested social model is federation, and the practical deployment reality is that friends do not have public servers. Moving the public endpoint to a lighthouse keeps the provider at home while preserving independence between networks.

**Consequences:**

- The provider needs outbound connectivity only.
- A lighthouse can serve multiple independent providers on distinct transfer ports.
- A lighthouse operator is trusted for availability and metadata privacy, not for control-plane integrity or confidentiality. End-to-end TLS prevents it from reading or forging traffic.
- A provider can register multiple lighthouses for redundancy and endpoint failover.

**Alternatives considered:**

- A single central control plane. Simpler, but recreates the central authority the project is trying to avoid.
- Requiring every provider to have a public VPS. Rejected: it excludes the home-provider case.
- A hosted managed service. Less work, but vendor-dependent and not federated.
- Running the provider and lighthouse together on the same public host. Useful as an option, but it does not solve the home-provider case.

### D2. Split authority: provider owns identity, device owns exposure

The provider controls the network-scoped facts: CA, host certificate, overlay addresses, groups, lighthouses, blocklist, and certificate expiry. The device controls local facts: TUN device, listen port, file paths, logging, unsafe routes, DNS, and the firewall rules that decide what the device exposes.

**Why:** in a federated model, joining a network must not give its administrator control of the device. The destination device's firewall is what makes a service reachable. If the provider could write firewall rules, a malicious provider could expose any service bound to the host. Keeping exposure local gives a clean separation of powers.

**Consequences:**

- The provider cannot enforce a network-wide inbound policy. Enforcement is per destination.
- The provider can still define groups and assign the device to them. That affects what the device can reach on other members, not what the device exposes.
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
- The provider's transfer endpoint is not an overlay address and adds no overlay route.
- Renumbering an existing network means reissuing every certificate and restarting every instance. It is cheap before devices join and expensive afterward.

**Alternatives considered:**

- Fixed `10.42.0.0/24` per network. Rejected: guaranteed collisions.
- IPv4-only with random `/24`. Simpler and compatible, but home-LAN collisions and birthday collisions become likely as the social graph grows.
- IPv6-only. Cleanest addressing, but too many services and users still assume IPv4.
- Network namespaces or VRFs to tolerate overlapping prefixes. Rejected for v1: high operational complexity.

### D4. One device key, provider-bound request signatures

The agent generates one Ed25519 device key and registers the public key with each provider it joins. Every provider request is signed over the provider identifier, HTTP method, path, body hash, and timestamp. Providers reject invalid, stale, or cross-provider replay.

**Why:** this avoids long-lived bearer secrets and gives each provider a stable device identity without a global account. Binding the signature to the provider identifier, rather than a transfer endpoint or origin, means changing lighthouses or provider IPs does not invalidate requests.

**Consequences:**

- A device compromise exposes all memberships, because all Nebula private keys and the device key live on the device. That is inherent; short certificate lifetimes and per-provider revocation limit the window.
- A provider sees the same device public key across the networks it hosts. This is acceptable for v1. Per-provider device keys are a privacy option if unlinkability across providers becomes important.
- The provider's control-plane TLS identity is separate from the device key and is pinned by the invite.

**Alternatives considered:**

- Bearer tokens per provider. Simpler, but secrets are easier to leak and harder to rotate safely.
- Binding signatures to the transfer endpoint. Rejected: endpoint changes and failover would break authentication.
- Using the Nebula key for request signing. Couples the network identity to the control-plane identity and complicates key rotation.

### D5. Typed, revisioned state; the agent renders the final configuration

Providers return a typed state document, not raw Nebula YAML. The document contains only network-scoped fields plus provider reachability metadata. The agent adds local fields, validates everything, and renders the final Nebula configuration.

```yaml
# provider -> agent, network-scoped
network: family
provider_id: pr_...
provider_name: Alice
control_plane_fingerprint: sha256:...
transfer_endpoints:
  - { lighthouse_id: lh_..., address: lh1.example:20001 }
  - { lighthouse_id: lh_..., address: lh2.example:20001 }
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
  - { overlay_ips: [fd12:3456:789a::1, 10.73.14.1], underlay: lh1.example:4242 }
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

**Why:** a typed schema lets the agent enforce the authority boundary mechanically. The agent rejects unknown fields and any attempt to set paths, ports, TUN devices, DNS, unsafe routes, hooks, or firewall rules. It validates certificate addresses and lighthouse addresses against `allowed_cidrs`. The provider's transfer endpoints are reachability metadata, not overlay routes.

**Revision handling:** every state carries a monotonically increasing revision. The agent ignores older revisions and applies newer ones only after validation. This makes polling idempotent and protects against out-of-order responses.

**Alternatives considered:**

- Server-rendered full Nebula config. Simpler server, but it leaks local decisions to the provider and makes the authority boundary hard to enforce.
- Raw YAML with a deny list. Brittle; new Nebula options could bypass the list.

### D6. One Nebula instance per membership under systemd; a separate lighthouse node

Each membership gets:

| Local resource | Allocation |
|---|---|
| TUN device | `fn0`, `fn1`, ... assigned by the agent |
| Listen port | `0` for clients; fixed for lighthouses |
| Config directory | `/var/lib/friendsnet/agent/memberships/<provider>-<network>/` |
| Cert/key files | inside that directory, mode `0600` |
| Service | `friendsnet-nebula@<provider>-<network>.service` |
| State | inside the same membership directory |

The agent writes files, validates with `nebula -test`, swaps atomically, and signals the instance. It does not own the Nebula process; systemd does. If the agent dies, tunnels stay up. If one instance fails, the others are unaffected.

The public lighthouse runs a separate `fnl` binary:

| Local resource | Allocation |
|---|---|
| Transfer tunnel listener | public TCP port, provider-facing |
| Transfer ports | range assigned to providers, device-facing |
| Claim listener | public TCP port, provider-facing |
| Nebula instance | one per enrolled provider/network, fixed UDP port |
| Config/state | `/etc/friendsnet/lighthouse/<instance>/`, `/var/lib/friendsnet/lighthouse/<instance>/` |
| Service | `friendsnet-lighthouse@<instance>.service` |

`fnl` runs the tunnel server and supervises the Nebula lighthouse instance. It is a public-facing component and should have a smaller feature surface than the agent. A host can run multiple `fnl` instances for different providers or networks.

**Why:** systemd gives process supervision, restart policy, and journal integration for free. A separate lighthouse binary keeps the public network-facing surface isolated from the device agent. A template unit makes the per-membership lifecycle visible to the operator.

**Alternatives considered:**

- The agent spawns and supervises Nebula children. More portable, but worse failure isolation and more code.
- One `fnl` process that serves every provider and network on a host. More shared state and a larger blast radius; per-instance processes are simpler to reason about.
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
- Renewal travels through a transfer endpoint like any other control-plane request.
- If the certificate's addresses or curve change, the agent restarts the instance and reports the interruption.

**Lighthouse certificates:** a lighthouse is a host in the network and receives a normal Nebula certificate. The provider signs it and delivers it over the transfer tunnel. Renewal follows the same threshold and validation rules. The lighthouse keeps its private key locally.

**Expiry recovery:** the device API key is independent of the Nebula certificate. An expired host certificate does not require a new invite; the provider can reissue to an authenticated device. This covers laptops that were offline longer than the certificate lifetime.

**CA rotation:**

1. Generate a successor CA.
2. Distribute a trust bundle containing the old and new CA to every host.
3. Sign renewed host certificates with the successor.
4. Retire the old CA only when no live host certificate depends on it, or when it expires.

Nebula has no intermediate CA chaining in `nebula-cert`; CAs are roots. Rotation is therefore a trust-bundle rollover, not a chain. The provider tracks which CA signed each host certificate and blocks premature retirement. The trust bundle is limited to the active and predecessor CA in v1.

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

The provider, agent, and lighthouse are Go binaries. The provider uses SQLite with WAL, embedded migrations, `net/http` with a small router, and server-rendered HTML without a separate frontend build. Certificate operations use Nebula's cert package directly rather than shelling out to `nebula-cert`.

**Why:**

- One static binary per component, easy to cross-compile and package.
- Embedding the cert package allows precise control over certificate version, validity, `NotBefore`, groups, addresses, and CA key encryption.
- SQLite keeps deployment to one host and one file; WAL gives adequate concurrency for a friend-scale service.
- Server-rendered HTML avoids a separate frontend build and works for a small admin UI.

**CA key storage:** CA private keys are encrypted at rest with a master key supplied at startup from a systemd credential or environment. The master key is not stored in the database. The provider decrypts the CA key into memory to sign; a database-only leak does not yield a usable CA key. HSM/PKCS11 support is a later hardening option.

**Control-plane identity:** `fnd init` generates a long-lived control-plane key and self-signed certificate. Its SPKI fingerprint is the provider pin used by agents and by the lighthouse tunnel. The certificate is used as a TLS server certificate toward agents, as a TLS client certificate toward lighthouses, and as the provider's stable identity in invites. Rotation invalidates existing invites in v1.

**Data model (initial):**

```text
providers(id, control_plane_cert, control_plane_key_enc, control_plane_fingerprint,
          master_key_ref, created_at)
networks(id, provider_id, name, prefix_v4, prefix_v6, groups_json, created_at)
cas(id, network_id, cert_pem, key_enc, fingerprint, not_after, predecessor_id, status)
devices(id, provider_id, api_pubkey, name, os, arch, agent_version, created_at, last_seen)
hosts(id, network_id, device_id, name, nebula_pubkey, cert_pem, groups_json, addresses_json,
      ca_id, revoked_at, cert_not_after, applied_revision, health_json)
lighthouses(id, network_id, provider_id, identity_pubkey, transfer_port, transfer_address,
            underlay_address, nebula_pubkey, cert_pem, nebula_ip, status, last_seen, created_at)
invites(id, network_id, token_hash, expires_at, proposed_name, proposed_groups_json,
        used_at, used_by_host_id)
audit(id, actor, action, target, at, details_json)
```

**Alternatives considered:**

- A dynamic language for faster iteration. Go wins on single-binary deployment, cross-compilation, and access to Nebula's cert package.
- Postgres. Unnecessary for a friend-scale provider and adds an operational dependency.
- A SPA frontend. More build and deployment complexity for a small admin surface.

### D10. Control-plane transport: reverse tunnel through a public lighthouse

A provider with no public address connects outbound to each registered lighthouse over mutual TLS. The lighthouse allocates a public TCP transfer port and keeps a persistent mapping. A device connects to the lighthouse's transfer port; the lighthouse opens a stream over the provider's outbound tunnel and pipes bytes to the provider's loopback device API. TLS is established end to end between the device and the provider.

```mermaid
sequenceDiagram
    autonumber
    participant Device as Device agent (fn)
    participant Lighthouse as Lighthouse (fnl)
    participant Provider as Provider (fnd, behind NAT)

    Device->>Lighthouse: TCP connect to port 20001
    activate Lighthouse
    Lighthouse->>Provider: Open stream over outbound mTLS tunnel
    activate Provider
    Note over Device,Provider: End-to-end TLS, provider certificate pinned by the invite
    Device->>Lighthouse: TLS bytes to provider
    Lighthouse->>Provider: Forward bytes
    Provider-->>Lighthouse: Response bytes
    Lighthouse-->>Device: Forward response
    Note right of Provider: Device API is loopback-only at port 8443
    Note over Lighthouse: Forwards bytes only, cannot read or forge
    deactivate Provider
    deactivate Lighthouse
```

**Why:**

- It works from behind NAT and with a changing IP: the provider dials out; the lighthouse never dials in.
- It solves enrollment bootstrap: a device without a certificate can reach the provider from the first request.
- It does not expose the provider's administration UI.
- End-to-end TLS with a pinned provider certificate means the lighthouse cannot read enrollment tokens or state, and cannot forge responses.
- The same tunnel can carry state polls, renewals, and health reports.

**Tunnel protocol:** mutual TLS with HTTP/2 CONNECT streams. The provider presents its control-plane certificate as a client certificate to the lighthouse. The lighthouse authenticates the provider fingerprint established during the claim, opens the requested transfer port, and maps each inbound TCP connection to a new CONNECT stream. The provider's tunnel client dials its loopback device API for each stream. A custom stream multiplexer or SSH remote forwarding are acceptable alternatives; the contract is the same.

**Security notes:**

- The lighthouse sees connection metadata, sizes, and timing, but not tokens or state bodies.
- The agent verifies the provider's SPKI pin from the invite before sending any request.
- The provider's control-plane fingerprint is stable across lighthouses and IP changes.
- The device API listener is loopback-only; the admin UI is a separate loopback listener and is never forwarded.
- The lighthouse can deny service but cannot impersonate the provider.

**Alternatives considered:**

- Termination at the lighthouse. Simpler TLS handling, but the lighthouse could read tokens and alter state. Rejected.
- Control-plane over the Nebula overlay. Requires a certificate before enrollment, so it needs a bootstrap channel anyway. It also couples control-plane availability to overlay connectivity.
- WireGuard or a general VPN between provider and lighthouse. More moving parts and another key distribution problem.
- SSH remote forwarding. Workable, but it brings an SSH server and its policy surface into the public lighthouse.

### D11. Reverse lighthouse enrollment and provisioning

The lighthouse starts first because the provider cannot accept an inbound connection.

```mermaid
sequenceDiagram
    autonumber
    actor Operator
    participant Lighthouse as Lighthouse (fnl)
    actor ProviderAdmin as Provider admin
    participant Provider as Provider (fnd, behind NAT)

    Operator->>Lighthouse: fnl init
    activate Lighthouse
    Lighthouse->>Lighthouse: Generate identity and Nebula keys, claim code, claim TLS certificate
    Lighthouse-->>Operator: Claim URL and one-time code
    Operator->>ProviderAdmin: Share claim URL and code securely
    ProviderAdmin->>Provider: Run fnd lighthouse claim --network family
    activate Provider
    Provider->>Lighthouse: Connect outbound, verify claim TLS pin, mTLS
    Provider->>Lighthouse: Submit claim code and provider identity
    Lighthouse->>Operator: Show provider identity and control-plane fingerprint
    alt Operator confirms
        Operator->>Lighthouse: Confirm claim
        Lighthouse->>Lighthouse: Allocate transfer port
        Lighthouse-->>Provider: Transfer endpoint and public Nebula underlay
        Provider->>Lighthouse: Signed Nebula certificate, CA, blocklist, and configuration
        Lighthouse->>Lighthouse: Run nebula -test, write config, start Nebula
        Lighthouse-->>Provider: Ready
        Note over Provider,Lighthouse: Reconnects use provider identity, no new claim code
    else Operator rejects
        Operator->>Lighthouse: Reject claim
        Lighthouse--xProvider: Claim rejected
    end
    deactivate Provider
    deactivate Lighthouse
```

**Flow:**

1. `fnl init` generates the lighthouse identity keypair, a Nebula keypair, a single-use time-limited claim code, a self-signed claim TLS certificate, and a public claim listener. It prints a claim URL containing its address, claim TLS pin, and code.
2. The operator shares the claim URL with the provider administrator over a trusted channel.
3. The provider runs `fnd lighthouse claim <url> --network family`. It connects outbound, verifies the lighthouse claim certificate pin, authenticates its own control-plane certificate, and presents the code.
4. The lighthouse displays the claiming provider identity and control-plane fingerprint. The operator confirms.
5. The lighthouse allocates a transfer port for the selected network and returns the endpoint; the provider records the lighthouse, signs the lighthouse's Nebula certificate, and sends the CA bundle, blocklist, and a typed lighthouse configuration over the tunnel.
6. The lighthouse validates the configuration with Nebula's config test, writes it, starts the Nebula lighthouse instance, and reports ready.
7. The provider stores the transfer endpoint, the lighthouse's public Nebula underlay, and its overlay identity, and includes them in future invites and state.

**Why the reverse direction:** the provider is behind NAT, while the lighthouse is public. The lighthouse can wait; the provider must dial out. The claim code is the authorization, and the operator confirmation prevents an unintended provider from claiming the lighthouse after a leaked code.

**Persistence:** the lighthouse stores the provider identity, transfer port, Nebula certificate, and configuration. On restart it restores them and waits for the provider's mTLS reconnect; no new code is needed. The provider reconnects using its control-plane certificate.

**Revocation:** either side can revoke. The lighthouse closes the transfer port and stops the Nebula instance; the provider removes the lighthouse and stops advertising the endpoint.

**Alternatives considered:**

- Provider pushes a pre-generated lighthouse certificate and config over SSH. Requires SSH access and a public provider or a separate channel; rejected.
- Lighthouse creates its own certificate signed by the CA. Requires the CA key on the lighthouse; rejected.
- A hosted provisioning service. Adds a central service and trust relationship; rejected for v1.

### D12. Provider and lighthouse deployment

The provider runs on a private host, typically a home server or laptop. The lighthouse runs on a public host with a stable IP or DNS name.

**Provider:**

- `fnd` binds the admin UI and device API to loopback.
- It makes outbound mTLS connections to registered lighthouses.
- It does not need Caddy, a public DNS name, or an inbound firewall rule.
- Remote administration is done over SSH or a private VPN, not through the public transfer port.
- The provider can register multiple lighthouses for redundancy.

**Lighthouse:**

- `fnl` listens on a public claim/tunnel port for providers and a configured TCP range for device transfer ports.
- It runs a Nebula lighthouse instance per enrolled provider/network on a fixed UDP port.
- It can host several providers, one `fnl` instance per provider/network, each with distinct transfer and UDP ports.
- It can be deployed with Docker Compose or a systemd unit.
- The operator must open the provider-facing TCP port, the transfer TCP range, and the Nebula UDP port.
- The operator sees provider identities, connection metadata, and Nebula discovery metadata. It cannot read control-plane payloads.

**Why:**

- The public attack surface is a small lighthouse process, not the CA-holding provider.
- The provider's CA and database stay at home.
- The same lighthouse can be shared by a group of friends, which makes federation practical without everyone running a VPS.

**Alternatives considered:**

- Provider and lighthouse on one public VPS. Still supported, but no longer the default.
- A reverse proxy such as Caddy in front of the lighthouse. The tunnel needs raw TCP forwarding, so a layer-4 proxy is the right shape; Caddy's HTTP reverse proxy is not sufficient for the transfer ports.
- A hosted lighthouse service. Useful later; out of scope for v1.

## Risks / Trade-offs

- **Provider compromise can mint certificates for its network.** → Per-network CA, encrypted key at rest, minimal provider host, audit, and a documented trust boundary. A compromised provider cannot issue for other networks or control device exposure.
- **Provider control-plane key compromise can impersonate the control plane.** → The control-plane key is separate from the CA key, so certificate issuance still requires the CA; rotate the control-plane identity and reissue invites, and keep the provider host minimal.
- **The lighthouse is a public single point of availability.** → Providers can register multiple lighthouses; agents fail over; existing Nebula tunnels survive a lighthouse outage. The transfer port mapping persists across restarts.
- **The lighthouse operator sees metadata.** → End-to-end TLS keeps tokens and state private. Document the metadata exposure and let providers choose their lighthouse operator.
- **The lighthouse can deny service.** → Multiple endpoints, health reporting, and a clear provider-unreachable state. A malicious lighthouse cannot forge or read traffic.
- **Provider control-plane pin rotation is disruptive.** → Use a long-lived control-plane identity in v1; rotation invalidates invites and requires a new invite. A signed pin transition is future work.
- **The provider is offline when a device needs to enroll or renew.** → Existing Nebula tunnels continue until certificate expiry; the agent backs off; the provider can reissue after expiry with the device API key.
- **The claim code is a bearer capability.** → Single-use, time-limited, operator confirmation, and mTLS binding to the provider identity.
- **Port range exhaustion or conflicts on a shared lighthouse.** → Reserve ports per provider, refuse conflicts, persist mappings, and expose capacity in the operator UI/CLI.
- **A provider may have multiple networks, each needing a Nebula lighthouse instance.** → Register one lighthouse instance per network; a host can run several instances with distinct ports.
- **Admin UI exposure through the transfer port would be dangerous.** → Separate loopback listeners; only the device API is forwarded; tests assert admin paths are unreachable through the transfer port.
- **Device compromise exposes every membership.** → Short certificate lifetimes, per-provider revocation, and a future `fn revoke-all` flow. There is no central kill switch by design.
- **Address collisions across independent providers.** → Random dual-stack prefixes, agent-side conflict detection, IPv6-only fallback, and renumbering before devices join.
- **Automatic renewal requires the CA key online.** → Master-key encryption protects backups, not a running compromise. Per-network CAs and a small provider reduce blast radius.
- **Agent and lighthouse run with elevated privileges.** → systemd hardening, fixed paths, capability bounding, no provider-supplied hooks, and validation before apply.
- **Nebula version drift across providers and lighthouses.** → Pin a minimum supported Nebula version, expose an API version, and reject incompatible peers with an actionable error.
- **Linux-only assumptions leak into the design.** → Keep the state, transfer, and exposure models platform-neutral, with Linux instance managers for v1.

## Migration Plan

This is a greenfield deployment; there is no data to migrate.

1. Build `fnd`, `fn`, and `fnl`; run the reverse-tunnel and two-provider acceptance tests locally with network namespaces or containers.
2. Deploy `fnl` on a public VPS; run `fnl init`; record the claim URL.
3. Run `fnd` behind NAT; create a network; run `fnd lighthouse claim --network`; confirm on the lighthouse; verify the transfer endpoint.
4. Verify the lighthouse receives its Nebula certificate and configuration, starts, and discovers two enrolled devices.
5. Create an invite; enroll a device through the transfer endpoint; verify exposure isolation and renewal.
6. Add a second lighthouse and verify endpoint failover; add a second provider and verify one agent joins both.
7. Roll out to friends with invite links, the agent package, and the lighthouse deployment guide.

Rollback for a provider deployment is stopping `fnd` and restoring the SQLite database plus the master key. For a lighthouse, revoke the provider or remove the instance and its state. For a client, `fn leave` removes one membership; uninstalling the agent stops and removes all instances.

## Open Questions

- Exact tunnel implementation detail: HTTP/2 CONNECT is the default; a stream multiplexer or SSH remote forwarding are acceptable alternatives.
- Default transfer port range size and whether a provider can request a specific port.
- How the operator confirms a claim in v1: CLI prompt only, or a small local web UI.
- Provider control-plane pin rotation mechanics and whether a signed transition is worth building before the first external user.
- Notification transport for expiry and offline warnings (email, webhook, or both).
- The precise API version negotiation window and minimum supported agent version.
- Whether per-provider device keys are worth the unlinkability benefit once there are more than a few providers.
