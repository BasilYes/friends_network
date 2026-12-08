# Proposal

## Why

Nebula provides a secure, peer-to-peer overlay network, but it deliberately leaves certificate issuance, device enrollment, rotation, revocation, multi-network lifecycle, and user-facing policy to the operator. Friends who want a private mesh currently face a choice between a hosted service and hand-rolled scripts that do not handle offline devices, multiple independent networks, or safe delegation.

This change builds a federated control plane and device agent that make Nebula usable by a small social group: each friend can own a network, any device can join several independent networks, and each device owner keeps control over what it exposes.

## What Changes

- Add `fnd`, a self-hosted provider server that owns per-network CAs, single-use invites, host inventory, certificate renewal, revocation/blocklists, CA rotation, audit, and lighthouse configuration.
- Add `fn`, a Linux device agent that generates and holds device and Nebula keys, enrolls with any number of independent providers, reconciles provider state into per-membership Nebula instances, and reports health.
- Define a federated invite and state protocol:
  - invite URL carrying provider URL, provider ID, network ID, CA fingerprint, and a single-use token
  - enrollment carrying device public keys only
  - typed, network-scoped state with a revision, signed by the device key
  - per-membership renewal, revocation, and CA rotation
- Introduce dual-stack overlay addressing from day one: Nebula certificate v2, a random IPv6 ULA per network, a random IPv4 `/24`, and agent-side conflict detection across memberships and local routes.
- Make firewall authority device-owned: providers supply identity, groups, and lighthouses; each device owns an exposure policy and renders its own inbound rules. Providers cannot open ports, set paths, choose TUN devices, inject DNS, or execute hooks.
- Ship Linux v1 packaging: systemd units for the provider and per-network Nebula instances, a static agent binary, deb/rpm packages, and a Docker Compose deployment for the provider plus Caddy and a lighthouse.
- Add a minimal web UI and CLI for provider administration: network creation, invites, host status, cert expiry, revocation, and CA rotation.

**Non-goals for v1:** macOS, Windows, mobile agents; subnet routers and exit nodes; relay automation; multi-admin roles; a global directory or dashboard; HA control planes; automatic CA rotation (manual rotation with a trust bundle is in scope).

## Capabilities

### New Capabilities

- `federation`: independent providers, invite-based trust, multi-provider device memberships, provider-scoped authority, and isolation between memberships.
- `enrollment`: device identity keys, single-use invite redemption, host certificate issuance, and the enrollment handshake.
- `certificate-lifecycle`: host certificate renewal, CA rotation with trust bundles, revocation, and per-membership blocklists.
- `overlay-addressing`: dual-stack address allocation, Nebula certificate v2, lighthouse/static-host mapping, and conflict detection across memberships and local routes.
- `device-exposure`: device-owned firewall policy, service exposure by group or host, local guardrails, and rendering of per-membership inbound rules.
- `agent-reconciliation`: signed state polling, atomic config application, validation and rollback, per-membership Nebula instance supervision, and health reporting.
- `provider-control-plane`: network and CA management, invitations, host inventory, lighthouse configuration, audit, and the admin UI/CLI.

### Modified Capabilities

None. This is a greenfield project with no existing specs.

## Impact

- New Go codebase with two binaries: `fnd` (provider server) and `fn` (agent/CLI).
- New SQLite schema and migrations for networks, CAs, devices, hosts, invites, memberships, and audit.
- New HTTP API and protocol versioning between agents and providers.
- New Linux systemd units and packaging; dependency on a supported Nebula release.
- New provider deployment artifacts: Docker Compose, Caddy configuration, backup guidance.
- No existing code, APIs, or data are affected.
