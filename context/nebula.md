# Nebula Context

Useful Nebula references collected while exploring the federated mesh design. Related local design: `openspec/changes/federated-nebula-mesh/`.

## Overview and indexes

- https://nebula.defined.net/docs/ Official overview: core features, PKI model, platform support, technical details, history.
- https://nebula.defined.net/docs/guides/ Index of Nebula guides: quick start, host discovery, NAT traversal, non-root, CA rotation, DNS, unsafe routes, FIPS.
- https://nebula.defined.net/docs/config/ Index of every configuration section: pki, lighthouse, relay, tun, firewall, listen, and others.

## Guides

- https://nebula.defined.net/docs/guides/quick-start/ End-to-end first network: CA, lighthouse, host keys and certificates, mobile/Docker links, one-year CA default.
- https://nebula.defined.net/docs/guides/sign-certificates-with-public-keys/ Generate keys on the device and sign only the public key with `nebula-cert sign -in-pub`; private key never leaves the device.
- https://nebula.defined.net/docs/guides/rotating-certificate-authority/ Staged CA rotation: add the new CA to trust bundles, sign new host certificates, remove the old CA; `pki.disconnect_invalid` and `nebula ctl reload`.
- https://nebula.defined.net/docs/guides/host-discovery/ Static host map versus lighthouse discovery; lighthouses must appear in every host's static map; `advertise_addrs` for port forwarding.

## Config reference

- https://nebula.defined.net/docs/config/pki/ `pki.ca` can hold multiple CAs; `pki.cert` can hold one v1 and one v2 certificate; blocklist, `disconnect_invalid`, reload semantics, PKCS11.
- https://nebula.defined.net/docs/config/lighthouse/ `am_lighthouse`, `hosts`, `interval`, `serve_dns`, allow lists, `advertise_addrs`, `calculated_remotes`.
- https://nebula.defined.net/docs/config/relay/ Relay support: `relays`, `am_relay`, `use_relays`; relays forward for peers but cannot relay to another relay.
- https://nebula.defined.net/docs/config/tunnels/ Tunnel lifecycle: `drop_inactive`, `inactivity_timeout`, automatic rekeying after about 234 packets.
- https://nebula.defined.net/docs/config/firewall/ Default-deny firewall; rule fields `port`, `proto`, `ca_name`/`ca_sha`, `host`, `group`/`groups`, `cidr`, `local_cidr`; groups are ANDed; no explicit deny.
- https://nebula.defined.net/docs/config/tun/ `tun.dev`, MTU, `tun.routes`, `unsafe_routes`, `use_system_route_table`; IPv6 requires MTU of at least 1280.
- https://nebula.defined.net/docs/config/listen/ `listen.host` and `port`; port 0 dynamically assigns and is recommended for roaming hosts; lighthouses need a fixed port.

## Nebula source and CLI behavior

- https://github.com/slackhq/nebula Nebula repo: supported platforms, technical overview, distribution packages, mobile app links.
- https://github.com/slackhq/nebula/issues/251 Multi-network discussion: run one instance per network with unique TUN and IP space; mobile stores multiple networks but only one active at a time (2022); closed as solved by documentation (2026).
- https://github.com/slackhq/nebula/issues/306 One lighthouse serving multiple overlay networks; closed feature request, useful context for multi-tenant hosting.
- https://raw.githubusercontent.com/slackhq/nebula/master/cmd/nebula-cert/ca.go `nebula-cert ca` flags: CA name and duration, network/group restrictions, encrypted key, certificate version, curve, PKCS11, QR; no parent-CA flag.
- https://raw.githubusercontent.com/slackhq/nebula/master/cmd/nebula-cert/sign.go `nebula-cert sign` flags: `-in-pub`, `-ca-crt`/`-ca-key`, groups, networks, duration, version, QR.
- https://raw.githubusercontent.com/slackhq/nebula/master/cmd/nebula-cert/main.go `nebula-cert` commands: `ca`, `keygen`, `sign`, `print`, `verify`.
- https://raw.githubusercontent.com/slackhq/nebula/master/main.go `configTest` path in Nebula's main: validates PKI, firewall, and config without applying system changes.
- https://raw.githubusercontent.com/slackhq/nebula/master/cmd/nebula-service/main.go `nebula-service -test` support; useful for validating config before a service reload.

## Mobile Nebula

- https://github.com/DefinedNet/mobile_nebula Official iOS/Android Flutter app source; manages sites, keys, certificates, and VPN profiles.
- https://raw.githubusercontent.com/DefinedNet/mobile_nebula/main/CHANGELOG.md Mobile changelog: certificate replacement, active VPN site behavior, IPv6 and roaming fixes.
- https://raw.githubusercontent.com/DefinedNet/mobile_nebula/main/lib/screens/enrollment_screen.dart Managed Nebula `dn.enroll` flow; confirms automatic enrollment is a Managed Nebula feature, not a self-hosted API.
- https://raw.githubusercontent.com/DefinedNet/mobile_nebula/main/lib/screens/siteConfig/add_certificate_screen.dart App generates its own keypair, shares the public key, imports a signed certificate via paste/file/QR, and can import a private key generated elsewhere.
- https://raw.githubusercontent.com/DefinedNet/mobile_nebula/main/lib/screens/siteConfig/scan_qr_screen.dart QR scanning used to import a certificate.

## Prior art and ecosystem

- https://github.com/forgekeep/nebula-mesh Self-hosted Nebula control plane in Go/SQLite/htmx with an agent, certificate rotation and revocation, mobile QR bundles, and multi-address support.
- https://raw.githubusercontent.com/forgekeep/nebula-mesh/main/docs/adr/0008-ca-rotation.md Design for hybrid CA rotation: successor CA, old-plus-new trust bundle, auto-rotate worker, retirement.
- https://raw.githubusercontent.com/forgekeep/nebula-mesh/main/docs/adr/0006-multi-address-overlay.md Design for multiple overlay addresses per host and network, dual-stack certificate v2, normalized address tables.
- https://raw.githubusercontent.com/forgekeep/nebula-mesh/main/docs/agent.md Agent enrollment, polling, atomic config writes, reload commands, and platform support notes.
- https://nebulacommander.com/docs/ Nebula Commander docs: self-hosted web UI, invitations, groups, DNS, ncclient, unsafe routes.
- https://nebulacdr.com/docs/usage/ncclient/usage/networks Search result notes several networks on one device via ncclient; the page timed out when fetched, so verify details before relying on them.

## Raw docs sources

Raw MDX is useful when the rendered docs time out. These are the exact sources fetched during the exploration.

- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/guides/quick-start/index.mdx Raw quick-start guide.
- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/guides/host-discovery/index.mdx Raw host-discovery guide.
- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/config/pki.mdx Raw `pki` config reference.
- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/config/firewall.mdx Raw `firewall` config reference.
- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/config/tun.mdx Raw `tun` config reference.
- https://raw.githubusercontent.com/DefinedNet/nebula-docs/main/src/content/docs/docs/config/listen.mdx Raw `listen` config reference.

## Transfer-point design notes

- A Nebula lighthouse is a discovery node; it does not forward data by default. Data relay is separate: `relay.am_relay` and `relay.use_relays`, and a relay cannot relay to another relay.
- A lighthouse can run without a TUN interface via `tun.disabled: true`, but it still needs a certificate, a fixed `listen.port`, and the CA trust bundle. Multiple lighthouse instances on one host need distinct UDP ports and config directories.
- `listen.port: 0` is recommended for roaming hosts and assigns a dynamic port. Lighthouses need a fixed port.
- The federated design adds a TCP reverse tunnel outside Nebula for control-plane traffic, because enrollment must work before a host has a Nebula certificate. The provider connects outbound; the lighthouse serves provider-signed, host-encrypted state and relays opaque invitation acceptance.
- One Nebula process serves one network. A host that serves multiple providers or networks runs multiple lighthouse instances with distinct ports and state.
