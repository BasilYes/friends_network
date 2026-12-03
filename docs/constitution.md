# Constitution — friends_network

Binding on every unit and process. A unit may tighten these rules, never relax them.

## Identity and scope

`friends_network` is an orchestration layer over [Nebula](https://nebula.defined.net/docs/) overlay networks for a small closed group: the owner and friends. Its job is to make three things routine instead of a manual PKI exercise — joining a network from a new device, rotating host certificates before they expire, and holding membership in more than one Nebula network at once.

It is **not** a VPN product for strangers, not a hosted service, and not a replacement for Nebula. Tunnels, encryption, NAT traversal, and the host firewall stay Nebula's job. This project owns the *lifecycle* around them: who is in which network, which certificate each device holds, and when it is replaced.

## Engineering standards

- Implementation language and runtime: **Rust**, decided 2026-12-01. Async runtime `tokio`; CLI parsing `clap`; serialization `serde`.
- Database access: **SQLite through SeaORM** (`sea-orm` + `sqlx-sqlite`), migrations in-repo. Handwritten SQL in application code is a review defect; migrations and SeaORM query builders only.
- External binaries: `nebula` and `nebula-cert` run as **subprocesses**, version pinned and checked at startup. We do not reimplement certificate formats or the tunnel.
- Dependency policy: prefer the official `nebula` / `nebula-cert` binaries and documented file formats over reimplementations. A new third-party dependency needs a stated reason and a licence check.
- Tests: every orchestration action that mutates network state needs a test that asserts the *resulting state*, not the command that produced it.
- Version control: `main` is always deployable; features arrive as branches with a requirement id in the branch or commit message.
- Formatting and lint: enforced by a command in the repo, not by convention.

## Security and data

- **Host private keys never leave the device that uses them.** The orchestrator generates or receives a public key and a signed certificate; it never holds, transports, or logs a host private key. If a design needs server-side key custody, that is a spec change requiring explicit owner approval.
- **The CA private key is the crown jewel.** Offline at rest, encrypted with a passphrase by default (Argon2, via `nebula-cert -encrypt`), never in the repository, never in logs, never transmitted. Turning encryption off is permitted, but it is an explicit flag whose effect is recorded in the audit log and reported by `status`. Signing happens on the host that holds it, and every signature leaves an audit record: host name, groups, IP, requester, timestamp.
- **Certificates are the authorization source.** Group membership comes from what the CA signed, never from what the orchestrator asserts. A tool that can rewrite groups without a signature has quietly become the CA.
- **Secrets:** no credentials or key material in code, committed config, logs, docs, or error messages. One deliberate exception: the **generated** Nebula config embeds the host key inline (a Nebula feature, chosen for full config control), so that file is a secret — mode 0600, inside the data dir, never committed, never included in a backup that leaves the machine.
- **Personal data:** minimum viable only — device name, public key, assigned overlay IP, owning person, last-seen operational state. No traffic content, no behavioural telemetry.
- **Rotation:** `TBD(owner)` — default certificate lifetime, rotation window before expiry, and what happens to a device that misses it.

## Operational standards

- **Deny by default.** Every generated config admits **no inbound traffic** until a rule says otherwise, with one exception: **ICMP is allowed from any host in the network**, so reachability is testable with `ping` the moment a device joins. Decided 2026-12-01. Everything else must be opened explicitly.
- **One writer per machine.** The CLI is a client; the service owns state, the CA unlock, the database and the Nebula child. No command reaches into the data dir directly, and nothing but the service opens `state.sqlite`. Enforced by architecture, not by convention.
- **ICMP is a diagnostic, not a permission.** It proves the tunnel works; it grants no service access. Its presence must never be cited as "the network is open".
- **Every open port is declared, recorded and visible.** A rule lives in the host's policy store with who added it and when; `status` lists open ports, and a port that cannot be traced to a rule is a defect.
- **Rules are per host, controlled by that host's owner.** A network owner cannot open or close ports on someone else's machine; enrollment moves identity, never authority.
- **Outbound is unrestricted; inbound is not.** Return traffic is handled by Nebula's conntrack, not by blanket allow rules.

- **Idempotency:** re-running any action converges. Adding the same device twice yields one device; re-issuing a certificate for an unchanged device is a no-op or a recorded rotation, never a duplicate.
- **Blast radius:** revoking or rotating one device must not disturb any other member of the network.
- **Reversibility:** every network mutation has a documented undo. A failed join leaves the device as it was.
- **Logging:** structured, keyed by device and network identifier; never key material, never full certificate bodies at info level.
- **No silent privilege:** the tool opens no firewall port and grants no local privilege beyond what Nebula itself requires, and says so when it does.

## Decisions log

- **2026-12-01 — Self-hosted PKI and lighthouses.** No managed Nebula service. Consequences that follow: the CA private key is ours to protect, certificate rotation is our code, lighthouse availability is our uptime problem, and there is no per-host recurring cost.
- **2026-12-01 — One CA per network, one network per person.** Each friend owns his own network and his own CA; there is no shared trust root and no group-based separation between people. A device therefore holds one host certificate per network it joins, each signed by a different person's CA. Consequence: trust is distributed by design, so no single instance may hold another person's CA key.
- **2026-12-02 — Rust, SeaORM/SQLite, Nebula as a subprocess.** Recorded in Engineering standards; the implementation language and the per-person tool model are settled, not open.
- **2026-12-02 — The policy editor ships in the MVP**, local to each host. Deny-by-default with no way to open a port would be unusable.

## Recommendations

- Declarative desired state (what the network should look like) over imperative command sequences (what to run next).
- One source of truth for membership; generated artifacts (configs, certs) are derived, never hand-edited.
- Fail loudly and early on a mismatch between expected and actual network state.

- **2026-12-02 — Platforms: Linux and Windows.** Both are first-class for MVP; anything else is unbuilt, not unsupported by design. Windows needs its own service-management path, tracked as `TBD(owner)` in the integrations doc.
- **2026-12-02 — All ICMP is allowed by default, IPv4 and IPv6.** Nebula's `proto: icmp` rule matches both ICMP and ICMPv6 packets (verified in `firewall.go`: the ICMP rule bucket is matched for both protocol numbers), so one rule covers "can I ping it" for either family. Nothing else is open inbound.
- **2026-12-02 — Bootstrap token lifetime: 15 minutes**, the same window as an invite. The token exists to survive one walk from the VPS console to the owner's machine.
- **2026-12-02 — Overlay IPs are chosen at invite creation**: the owner may specify one, otherwise the tool takes a random free address from the network's pool.
- **2026-12-02 — TLS material for the listener is self-signed, generated at first start.** The identity that matters is the pinned fingerprint, not a public CA chain.
- **2026-12-02 — More than one lighthouse per network.** At least two, so losing one host does not stop new discovery.

## Open decisions

These are the questions still unanswered. Everything else raised during clarification is either decided in the decisions log above or recorded in a requirement.

Numeric NFR targets (latency, uptime, throughput) are a separate kind of gap: they are marked `TBD(owner)` inside the owning unit's requirement table, because a missing number blocks *validation*, not implementation, while a missing behavioural decision blocks both.

- `TBD(owner)` Invite token encoding and what, if anything, signs it.
- `TBD(owner)` Whether the friend may choose the device name, or the owner fixes it in the invite.
- `TBD(owner)` Where the additional lighthouses are hosted.
- `TBD(owner)` Windows service management: a native service wrapper, or a scheduled task.
- `TBD(owner)` Whether `status` probes lighthouse reachability or only reads local state.
