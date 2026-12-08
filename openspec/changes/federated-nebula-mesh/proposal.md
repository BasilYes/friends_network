# Proposal

## Why

Nebula provides a secure, peer-to-peer overlay network, but it deliberately leaves certificate issuance, device enrollment, rotation, revocation, multi-network lifecycle, and user-facing policy to the operator. Existing self-hosted control planes generally assume the provider has a public address, which is unrealistic for friends running the provider at home behind NAT or a dynamic IP.

A public lighthouse can act as the stable transfer point: providers connect outbound to it, devices reach the provider through it, and the lighthouse also serves Nebula discovery. That removes the requirement for a public provider. It also means the lighthouse itself needs an enrollment flow that starts on the lighthouse side, because the provider cannot accept an inbound provisioning connection.

This change builds a federated control plane, device agent, and lighthouse/transfer node that make Nebula usable by a small social group: each friend can own a network from a home connection, any device can join several independent networks, and each device owner keeps control over what it exposes.

## What Changes

- Add `fnd`, a self-hosted provider server that owns per-network CAs, single-use invites, host inventory, certificate renewal, revocation/blocklists, CA rotation, audit, and lighthouse registration. `fnd` runs behind NAT, binds administration to loopback, and connects outbound to one or more lighthouses.
- Add `fn`, a Linux device agent that generates and holds device and Nebula keys, enrolls with any number of independent providers through lighthouse transfer endpoints, reconciles provider state into per-membership Nebula instances, verifies a pinned provider control-plane identity, and reports health.
- Add `fnl`, a lighthouse/transfer node that runs on a stable public endpoint, accepts outbound provider tunnels, exposes a public transfer port per provider network, forwards control-plane streams end to end, and serves as the Nebula lighthouse for the enrolled network.
- Define a reverse lighthouse enrollment flow: the lighthouse starts first, generates a single-use claim code and its own keys, and waits. The provider then connects outbound to claim the lighthouse, establishes the transfer tunnel, signs the lighthouse's Nebula certificate, and sends its network configuration over the tunnel.
- Define a federated invite and state protocol:
  - invite carrying transfer endpoint list, provider ID, provider control-plane fingerprint, network ID, CA fingerprint, and a single-use token
  - enrollment and state carried through a lighthouse transfer endpoint, with no inbound provider port
  - typed, network-scoped state with a revision, signed by the device key
  - per-membership renewal, revocation, and CA rotation
- Introduce dual-stack overlay addressing from day one: Nebula certificate v2, a random IPv6 ULA per network, a random IPv4 `/24`, and agent-side conflict detection across memberships and local routes.
- Make firewall authority device-owned: providers supply identity, groups, and lighthouses; each device owns an exposure policy and renders its own inbound rules. Providers cannot open ports, set paths, choose TUN devices, inject DNS, or execute hooks.
- Ship Linux v1 packaging: systemd units for the provider, agent, and lighthouse, a static agent binary, deb/rpm packages, and a Docker Compose deployment for the public lighthouse.
- Add a minimal web UI and CLI for provider administration: network creation, invites, host status, cert expiry, revocation, CA rotation, and lighthouse management.

**Non-goals for v1:** macOS, Windows, mobile agents; subnet routers and exit nodes; Nebula data-plane relay automation; multi-admin roles; a global directory or dashboard; HA providers; automatic CA rotation (manual rotation with a trust bundle is in scope). A provider with a public address can still be used, but it is not required.

## Capabilities

### New Capabilities

- `federation`: independent providers, invite-based trust, provider reachability through public transfer points, multi-provider device memberships, provider-scoped authority, and isolation between memberships.
- `enrollment`: device identity keys, single-use invite redemption through a lighthouse transfer endpoint, host certificate issuance, and the enrollment handshake.
- `certificate-lifecycle`: host certificate renewal, CA rotation with trust bundles, revocation, and per-membership blocklists.
- `overlay-addressing`: dual-stack address allocation, Nebula certificate v2, lighthouse/static-host mapping, and conflict detection across memberships and local routes.
- `device-exposure`: device-owned firewall policy, service exposure by group or host, local guardrails, and rendering of per-membership inbound rules.
- `agent-reconciliation`: signed state polling through transfer endpoints, endpoint failover, atomic config application, validation and rollback, and health reporting.
- `provider-control-plane`: local-first provider operation, control-plane identity pinning, network and CA management, invitations, host inventory, lighthouse registration, audit, and the admin UI/CLI.
- `lighthouse-transfer`: stable public transfer endpoints, provider-initiated reverse tunnels, per-provider port allocation, end-to-end control-plane TLS, endpoint lists and failover, and provider-offline behavior.
- `lighthouse-enrollment`: lighthouse-initiated claim codes, provider outbound claiming, Nebula certificate and configuration provisioning over the tunnel, reconnect persistence, and revocation.

### Modified Capabilities

None. This is a greenfield project with no existing specs.

## Impact

- New Go codebase with three binaries: `fnd` (provider server), `fn` (agent/CLI), and `fnl` (lighthouse/transfer node).
- New SQLite schema and migrations for providers, networks, CAs, devices, hosts, invites, lighthouses, transfer endpoints, and audit.
- New reverse-tunnel protocol between providers and lighthouses, and a pinned control-plane TLS identity for agents.
- New HTTP API and protocol versioning between agents and providers.
- New Linux systemd units and packaging; dependency on a supported Nebula release.
- New deployment shape: a public lighthouse host with a TCP transfer port range and a Nebula UDP port, and a private provider that needs outbound connectivity only.
- No existing code, APIs, or data are affected.
