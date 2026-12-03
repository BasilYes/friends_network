# friends-network — service

## Purpose

Orchestrates Nebula networks for a closed group: enrolls a new device into one or more networks, issues and rotates host certificates, and keeps membership consistent across the group. It must never be the thing that holds a host private key.

Ships as **two processes from one distribution**: `fnet` (CLI, short-lived, what a person runs) and `fnet service run` (long-lived, owns state, the CA unlock and the Nebula child). They talk over a local socket only — [ipc.md](ipc.md). The CLI never opens the database or the data dir directly; if it did, the split would be decoration.

## Distribution

- Artefact: `TBD(owner)` — single binary, container, or package per platform.
- Runtime: Rust, one static binary per platform. `nebula` and `nebula-cert` are invoked as subprocesses, never reimplemented.
- Exposed ports and protocols: `4243/tcp` HTTPS for the public listener; `4242/udp` for Nebula itself. Nothing else inbound.
- Platforms: Linux and Windows. TLS material for the listener is self-signed, generated at first start; the pinned fingerprint is the identity, not a public CA chain.
- Configuration surface: declarative desired state per network plus a CLI. Command surface: [cli.md](cli.md). The generated Nebula config embeds the PKI inline (a Nebula feature), so it is a secret file written `0600` inside the data dir — see [integrations.md](integrations.md).
- Resource expectation: small; this is a control-plane tool, not a data path component.

## API

The wire contract is `api.md` in this folder: six methods, their credentials, request and response fields, and a closed set of twelve error codes. This section is the reasoning; `api.md` is the contract. When they disagree, `api.md` wins and this section is the bug.

**Transport.** One listener, HTTPS, default port 4243, path prefix `/v1`. Nothing else is exposed.

The client always verifies the server's TLS SPKI digest; during bootstrap the digest is not yet known, so identity is proven by a signature over a nonce instead (see below). No endpoint authenticates callers with a client certificate — the friend's device has no certificate yet, which is the entire point.

The operator-facing surface is `cli.md`; the wire surface is `api.md`; the process-to-process surface on one machine is `ipc.md`. They are separate documents on purpose: one describes what a person types, one what a client sends over the network, one what the CLI asks the local service.

| Operation | Method and path | Caller | Credential |
|---|---|---|---|
| `getHealth` | `GET /v1/health` | anyone | none, rate-limited, discloses no membership |
| `getIdentity` | `GET /v1/identity?network=<name>` | owner's PC | none; returns public key, TLS digest, nonce |
| `postBootstrapProof` | `POST /v1/bootstrap-proof` | owner's PC | nonce from `getIdentity` |
| `postBootstrapCertificate` | `POST /v1/bootstrap-certificate` | owner's PC | sealed to the lighthouse public key from the bootstrap token |
| `postEnroll` | `POST /v1/enroll` | friend's device | invite token, 15 minutes, single use |
| `postRelaySign` | `POST /v1/relay/sign` | lighthouse only, over the overlay | source certificate must be the network's lighthouse |

**Bootstrap is a two-step identity proof, not a trust-on-first-use shortcut.** `getIdentity` returns the lighthouse public key and a single-use nonce. The PC compares that key against the key carried in the bootstrap token the owner carried by hand, then asks for a signature over the nonce and verifies it. Only then does it sign a certificate — and it signs the *public key it was shown*, via `nebula-cert sign -in-pub`, never a key it generated itself. A mismatch anywhere aborts with no certificate and no partial state.

**Delivery is sealed, not merely signed.** The certificate bundle is sealed to the lighthouse public key, so a party that knows the endpoint but not the token cannot read the identity material or substitute its own. The lighthouse installs and starts; it never receives `ca.key`, and `R-015` asserts the file is absent before any signing path runs.

**Enrollment is synchronous and fails fast.** `/v1/enroll` returns the certificate, an error code, or `503 owner_offline` — there is no queue, no job id to poll, and no endpoint that accepts a request for later. `requestId` exists for log correlation only. The lighthouse validates nothing about the token: it relays, so it cannot become an authority.

**Errors are a closed set.** Twelve codes in the schema, each one a decision the client can act on (`invite_expired` → ask for a new invite, `owner_offline` → try again when the owner is at the machine, `ip_conflict` → owner must reassign). Messages are one sentence and never contain tokens or key material. An implementation that invents a thirteenth code has broken the contract.

**Headers.** `X-Client-Version` is required on `/v1/enroll` and checked before any relay, so a stale client fails in milliseconds instead of after a round trip through the overlay. `Retry-After` accompanies every `429`.

## Firewall generation

Every generated config starts with **deny-all inbound except ICMP from hosts in the same network**, unrestricted outbound, conntrack on. The ICMP rule exists so a new device can be verified with `ping` before any service is opened; it is a diagnostic, never a claim that the host is reachable for real work. Opened TCP/UDP ports come only from the host's policy store, each with the rule that opened it and the timestamp. `status` must show the open (or empty) list, because "tunnel up, nothing but ping" is the intended default and must not look like a failure. Editing that policy is `000003`, not this unit's bootstrap path.

## Dependencies

Every external counterpart — `nebula-cert` argv contract, `nebula` runtime and reload, OS file modes, outbound traffic list, version matrix — is specified in [integrations.md](integrations.md). That file is the contract for anything this unit drives but does not own.

- Upstream: `nebula`, `nebula-cert` binaries — required, version pinned.
- Upstream: our own CA private key holder — required for any signing operation; the failure mode when it is unavailable must be explicit ("cannot enroll", not "enrolled without a certificate").
- Upstream: our own lighthouses — **at least two per network**, each with a static global IP, as Nebula requires. A network with no reachable lighthouse cannot form, so their availability is a hard dependency, not an optimisation. Hosting of the additional nodes is `TBD(owner)`.

## Non-functional requirements

| Property | Target | Measured by | Owner |
|---|---|---|---|
| Enrollment time (new device, end to end) | TBD(owner) | timed dry run on a clean device | TBD(owner) |
| Rotation without connectivity loss | zero dropped tunnels during rotation | continuous ping across rotation | TBD(owner) |
| Certificate lifetime / rotation lead time | TBD(owner) | certificate validity window | TBD(owner) |
| Concurrent networks per device | TBD(owner) — "multiple" needs a number | config count on a test device | TBD(owner) |
| Uptime | TBD(owner) — relevant only if a control service exists | probe | TBD(owner) |

## Open decisions

- **Decided 2026-12-01:** self-hosted CA and lighthouses. No third-party API in the trust path.
- **Decided 2026-12-01:** each person runs the tool for his own network and holds his own CA key; no instance holds another person's key.
- **Decided 2026-12-01:** one CA per network, one network per person. This unit must be able to hold membership in several networks whose CAs it does not control, and must never require another person's CA private key.
- **Decided 2026-12-01:** enrollment travels device → lighthouse (public listener) → owner fnet (overlay), and fails fast if the owner's host is off the overlay.
- `TBD(owner)` Whether the friend may choose the device name, or the owner fixes it in the invite.
