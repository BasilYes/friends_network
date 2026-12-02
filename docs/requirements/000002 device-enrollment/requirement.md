# 000001 Device enrollment

Status: clarified
Owner: gateway-owner
Opened: 2026-12-01

## Intent

Getting a friend's new device onto one person's Nebula network is currently a manual PKI exercise: generate keys, sign a certificate on the CA host, hand files around, edit a config. Every step is a chance to leak a private key or fat-finger a group. The owner wants a friend to be able to join by receiving three short values and running one command, without the owner's CA key ever leaving his machine and without opening a port on anyone's router.

Success is a friend who has never used `nebula-cert` holding a working tunnel in a couple of minutes, and an owner who can answer "who let this device in, and when" from a record.

## Users and scenarios

- **Network owner** — wants to invite a specific friend's specific device into a specific network with specific groups, without leaving his desk or touching the friend's machine. Current workaround: manually run `nebula-cert sign`, then send files over a chat app, which usually means the private key travels too.
- **Friend** — receives an invite (lighthouse address, port, token, CA fingerprint), runs one command on the new device, gets a working tunnel. Current workaround: asks the owner to walk him through it, and the owner ends up doing it remotely.
- **Owner, later** — needs to see what he authorised: which device, which groups, which invite.

## Acceptance criteria

- **R-001** GIVEN the owner issues an invitation WHEN it is generated THEN it contains exactly: lighthouse address, lighthouse port, token, CA certificate fingerprint — and authorises one device in one named network only.
- **R-002** GIVEN an invitation issued at time T WHEN a device presents its token after 15 minutes THEN enrollment is rejected with an "invitation expired" error distinct from authentication failure, and the device writes no config.
- **R-003** GIVEN an invitation WHEN a second device attempts enrollment with the same token THEN it is rejected with "invitation already used", and the first device's certificate is unaffected.
- **R-004** GIVEN a device enrolling WHEN it transmits to the relay THEN the payload contains its public key and never its private key; the private key exists only on the device before, during, and after enrollment.
- **R-005** GIVEN a certificate is returned WHEN its CA fingerprint differs from the one in the invitation THEN the device aborts, writes no config, refuses to trust the network, and reports a chain verification failure.
- **R-006** GIVEN the owner's host is not on the overlay WHEN a device submits a valid, unexpired token THEN the request fails within 30 seconds with an explicit "owner offline" message, and no request is retained anywhere for later processing.
- **R-007** GIVEN a valid invitation and an online owner WHEN enrollment runs on a clean supported device THEN a tunnel is established such that the new host can reach the lighthouse and one existing host inside 120 seconds at p95.
- **R-008** GIVEN a device that already completed enrollment with a still-valid certificate WHEN it re-runs enrollment with the same token THEN it receives the same certificate and no second host appears in the network inventory.
- **R-009** GIVEN two devices enrolling into the same network WHEN both are assigned an overlay IP THEN the addresses are distinct, and an address already in use is rejected at signing time rather than at connect time.
- **R-010** GIVEN any successful signature WHEN the owner inspects the audit log THEN there is exactly one record containing timestamp, device name, overlay IP, groups, invitee identity, and token id — and no key material.
- **R-011** GIVEN a device enrolling WHEN it is behind a NAT with no port forwarding THEN enrollment still succeeds; no inbound port is opened on the device or on the owner's host.
- **R-012** GIVEN a device submitting an enrollment request WHEN it asks for groups or an IP different from the invitation THEN the values from the invitation win, and the divergence is recorded.
- **R-013** GIVEN the lighthouse receives enrollment traffic WHEN it processes a request THEN it holds no CA key material and cannot produce a certificate on its own; with the owner's host down, no certificate can be minted by any means through the lighthouse.
- **R-014** GIVEN a device completes enrollment WHEN its config is generated THEN the firewall admits nothing but ICMP from hosts in the same network — every TCP and UDP port is closed.
- **R-015** GIVEN an enrolled device WHEN the owner inspects `status` THEN it reports the tunnel as up, that ICMP answered, and the exposed TCP/UDP ports as an explicit (possibly empty) list, so "nothing reachable" is visible rather than mistaken for a broken connection.
- **R-016** GIVEN an invite is issued WHEN it is displayed THEN it is one copyable string with a version prefix, and `fnet join <that string>` is the only input the friend provides — no separate address, port, fingerprint or token arguments.
- **R-017** GIVEN a malformed, truncated or wrong-version blob WHEN `fnet join` parses it THEN it fails locally before any network call, naming the specific defect (missing field, bad encoding, unsupported version) rather than reporting a connection error.

## Constraints

- CA private key stays on the owner's host, offline when not signing; the signing service is the only process that touches it.
- The owner's host reaches the lighthouse over the Nebula overlay; it is not publicly reachable.
- The lighthouse's enrollment port is internet-facing by necessity — token-gated and rate-limited.
- One CA per network, one network per person. No shared trust root, no cross-network authority.

## Out of scope

- Certificate rotation and revocation (separate requirement).
- Joining a second network from one device beyond the config plumbing Nebula already supports.
- Any graphical interface.
- Any non-blob delivery: QR code, clickable link, or hosted page. **Decided 2026-12-01:** MVP ships a copyable blob only; QR and link are later work and must not change the blob's contents.
- Managing lighthouses themselves, or deploying Nebula binaries.
- Friend-to-friend invitation without the network owner.

## Open questions

- **Decided 2026-12-01:** the friend runs a CLI; one copyable blob pasted into an existing chat is the delivery channel; QR and link are future work.
- `TBD(owner)` Invite token encoding and signing — canonical entry in `docs/constitution.md`.
- **Decided 2026-12-02:** the overlay IP is chosen at invite creation — the owner may specify one, otherwise a random free address is taken from the network's pool.
- `TBD(owner)` Whether the friend may choose the device name.
