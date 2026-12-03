# friends-network — integrations

Every interaction this unit has with anything that is not itself, including counterparts that are not part of the project. For each one: the transport, the exact format, what we send, what we accept, and what we do when it fails. A counterpart that is external is described here in the same detail as an internal one — "it's somebody else's API" is not a reason for the code agent to guess.

Related: [service unit](service.md) · [wire API](api.md) · [CLI](cli.md) · [database](../database/database.md)

## Integration map

| Counterpart | Kind | Direction | Transport | Specified in |
|---|---|---|---|---|
| `nebula-cert` | external binary | we invoke | argv, files, exit code | [§1](#1-nebula-cert) |
| `nebula` runtime | external binary | we supervise | config file, signals, control socket, exit code | [§2](#2-nebula-runtime) |
| Nebula overlay | external protocol | peers do, we configure | UDP 4242, Nebula's own protocol | [§3](#3-nebula-overlay) |
| owner fnet cli ↔ owner fnet service | internal, same unit | both | Unix socket / named pipe | [ipc.md](ipc.md) |
| owner fnet | our unit | both | HTTPS `/v1` | [api.md](api.md) |
| lighthouse fnet | our unit | both | HTTPS `/v1` over overlay | [api.md](api.md) |
| friend fnet | our unit | both | HTTPS `/v1` | [api.md](api.md) |
| network owner (person) | human | both | CLI, prompts | [cli.md](cli.md) |
| network friend (person) | human | one-way | one pasted blob | [cli.md](cli.md#fnet-join) |
| operating system | environment | both | files, modes, signals, systemd | [§4](#4-operating-system) |
| SQLite file | file format | both | SeaORM / sqlx | [database.md](../database/database.md) |

Anything not in this table is an integration we do not have. There is no telemetry endpoint, no licence check, no update phone-home, and no analytics.

## 1. `nebula-cert`

The only thing allowed to create or sign certificates. We never parse or emit certificate DER ourselves.

### Invocations we use — exactly these, nothing else

| Purpose | Command |
|---|---|
| Keypair on the device that will use it | `nebula-cert keygen -out-pub <pub> -out-key <key> [-curve 25519]` |
| Create the CA | `nebula-cert ca -name <network> -duration <d> -out-crt <crt> -out-key <key> -encrypt` |
| Sign a public key we were handed | `nebula-cert sign -ca-crt <ca.crt> -ca-key <ca.key> -in-pub <pub> -name <host> -networks <ip/prefix> -groups <g1,g2> -duration <d> -out-crt <crt>` |
| Confirm the chain a device received | `nebula-cert verify -ca <ca.crt> -crt <host.crt>` |
| Read a certificate | `nebula-cert print -path <crt> -json` |

`-in-pub` is mandatory in our signing path: it signs a key that already exists on someone else's machine, so a private key never has to travel. A signing invocation without `-in-pub` is a bug, not a style choice.

### Version and flag contract

- Pinned minor version recorded in `fnet version`; the service asserts it at startup and refuses to start outside the supported range rather than failing later at signing time.
- Flags above are verified against `v1.12.0` (released 2026-10-29). `-networks` replaced the deprecated `-ip`; we never emit `-ip`.
- `-encrypt` uses Argon2 and prompts on stdin when the key is written or read. The passphrase is passed through the stdin reader, never as an argument — arguments are visible in `ps`.

### Output and failure contract

| Situation | Exit | stdout | Our behaviour |
|---|---|---|---|
| Success | 0 | nothing we parse | continue |
| Bad flag or missing required value | 2 or non-zero with usage text | usage on stderr | surface verbatim, exit 2 |
| Wrong passphrase | non-zero | error on stderr | exit 5, no partial file kept |
| Existing output file | non-zero | error on stderr | our caller should have checked first; surface it |
| Unknown flag on this version | non-zero, usage | stderr | exit 4 with "unsupported nebula-cert version", never a silent fallback |

We do not parse stdout. We rely on exit code plus the existence and content of the output files, and we re-read what was produced with `print -json` when we need fields.

## 2. `nebula` runtime

Run as a supervised child process, one per host, one per network joined.

### Lifecycle

| Action | Command or signal | Notes |
|---|---|---|
| Validate a rendered config | `nebula -test -config <file>` | Non-zero exit means faulty config. We never validate ourselves. The printed result redacts inline private keys, but that output is never logged. |
| Start | `nebula -config <file>` | Child of `fnet`; stdout/stderr captured to the log, not parsed beyond level. |
| Reload after a policy change | `nebula ctl reload -config <file>` | Same control socket the config implies. |
| Stop | `SIGTERM`, then `SIGKILL` after 10 s | Never leave an orphan holding the TUN device. |
| Inspect | `nebula ctl list-hostmap`, `nebula ctl print-cert` | Used by `fnet status --peers`, not in the hot path. |

### Config file we generate

Deterministic, always overwritten, marked as generated in a header comment. Fields we emit and nothing else:

```yaml
# GENERATED by fnet — do not edit; changes are overwritten on next render
# This file contains a private key by design: mode 0600, inside the data dir only.
pki:
  ca: |
    -----BEGIN NEBULA CERTIFICATE-----
    <CA PEM, one or more certificates concatenated>
    -----END NEBULA CERTIFICATE-----
  cert: |
    -----BEGIN NEBULA CERTIFICATE-----
    <host certificate PEM>
    -----END NEBULA CERTIFICATE-----
  key: |
    -----BEGIN NEBULA X25519 PRIVATE KEY-----
    <host private key PEM — never leaves this machine>
    -----END NEBULA X25519 PRIVATE KEY-----
static_host_map:
  "10.42.0.1": ["203.0.113.10:4242"]
lighthouse:
  am_lighthouse: false
  hosts:
    - "10.42.0.1"
listen:
  host: 0.0.0.0
  port: 4242
punchy:
  punch: true
tun:
  dev: nebula1
  drop_local_broadcast: false
  drop_multicast: false
  tx_queue: 500
  mtu: 1300
firewall:
  conntrack:
    tcp_timeout: 12m
    udp_timeout: 3m
    default_timeout: 10m
  outbound:
    - port: any
      proto: any
      host: any
  inbound:
    - port: any
      proto: icmp
      host: any
logging:
  level: info
  format: text
```

Rules for this file:

- The `inbound` list contains exactly the policy rows. No default beyond the seeded ICMP rule.
- **The ICMP rule covers IPv4 and IPv6.** Nebula parses only `any|tcp|udp|icmp`, and its matcher puts both `IPProtocolICMP` and `IPProtocolICMPv6` through the same ICMP rule bucket (`firewall.go`). So `proto: icmp` is genuinely "all ICMP" — there is no `icmpv6` proto value, and none is needed.
- `am_lighthouse: true` and an empty `static_host_map` for the lighthouse host itself.
- **PKI is inline, not by path.** Nebula accepts either a path or a YAML multiline string for `pki.ca`, `pki.cert` and `pki.key` (documented at nebula.defined.net/docs/config/pki). We inline all three: one generated file is the whole host identity, with no stale-path failure mode and no second file to keep in sync when a certificate rotates.
- **Consequence: the generated config is a secret.** It carries the host private key, so it is written `0600` and lives only inside the data dir. It is never committed, never copied to a backup that leaves the machine, and never echoed by any command. A config that is world-readable is a leaked host key.
- Paths elsewhere in the config (`tun.dev` aside) are absolute; one `tun.dev` per network, unique per machine.
- The renderer is shared by bootstrap, enrollment and policy change, so a config always looks the same regardless of which command wrote it.

### Runtime failure contract

| Symptom | Meaning | Our behaviour |
|---|---|---|
| `-test` non-zero | Rendered config invalid | Abort the change, keep the previous config |
| Exit within 5 s of start | Bad cert, bad key path, TUN permission | Report the captured stderr, mark `degraded`, do not retry more than twice |
| Repeated crash loop | Environment problem, not a config problem | Backoff, then stop and report; never spin |
| `ctl reload` non-zero | Running instance rejected the new config | Restore previous file, reload again, exit non-zero |

## 3. Nebula overlay

Not our protocol. We specify only the parts we set: addressing, ports, and who may talk to whom.

| Property | Value | Set by |
|---|---|---|
| Transport | UDP 4242 between hosts, direct peer-to-peer after discovery | Nebula |
| Discovery | Lighthouse answers lookups; at least one per network | our config + lighthouse cert |
| Identity | Host certificate: name, overlay IP, groups, validity | our CA |
| Authorisation | Firewall rules matching certificate groups | our policy renderer |
| Address range | One `10.x.y.0/24` per network, never overlapping another joined network | `fnet init` |
| MTU | 1300 in generated config, conservative for mixed paths | our renderer |

Everything else — encryption, handshake, NAT traversal, relay behaviour — is Nebula's and is deliberately not restated here, so this document cannot drift from upstream.

## 4. Operating system

| Integration | Contract |
|---|---|
| Files | All state under one data dir. CA key `0600`, host keys `0600`, generated Nebula configs `0600` (they carry the host key inline), certs `0644`, database `0600`. Modes re-checked before every signing operation; a looser mode refuses to sign. |
| Atomic writes | Render to `<file>.new`, `fsync`, `rename`. A reader never sees a half-written config. |
| User | Runs as the invoking user. The lighthouse service runs as a dedicated system user with no shell; it never needs the CA key, and refuses to start if one is present. |
| Signals | `SIGTERM` → stop Nebula child, exit 0. `SIGHUP` → re-render and reload. `SIGINT` → same as `SIGTERM` in `serve`, abort in one-shot commands. |
| systemd (Linux) | `fnet lighthouse serve` is the only long-running mode; unit is `Type=simple`, `Restart=on-failure`, `RestartSec=5`, no privileges beyond `CAP_NET_ADMIN` for the child Nebula process. |
| Windows service | The same `serve` mode wrapped as a Windows service (SIGTERM equivalent is a service stop). `TBD(owner)`: native service wrapper versus scheduled task. File modes become ACLs on the data dir; the CA key must be readable only by the service account. |
| Platform parity | Linux and Windows are both first-class. Paths, TUN device naming (`nebula1` on Linux, adapter name on Windows) and signal handling differ; the config renderer must not assume POSIX. |
| Clock | Certificate validity depends on system time. A host more than a few minutes skewed may fail to validate peers; we log a warning when the clock differs from the certificate's `notBefore` by more than 5 minutes. |
| Locale | Output is UTF-8, English, no locale-dependent formatting. Timestamps are RFC 3339 UTC. |

## 5. Human integration points

Described in full in [cli.md](cli.md); the interaction *formats* live here.

| Interaction | Format | Rules |
|---|---|---|
| Passphrase prompt | TTY prompt, no echo, twice on creation | Never accepted as an argument; never echoed; never logged |
| Invite handover | One copyable blob, whitespace-tolerant | Carries no secret beyond a 15-minute single-use token; safe to paste in a chat the owner already trusts |
| Bootstrap handover | IP, port, token, typed by the owner | Human carriage is the trust anchor; the tool must not accept these from a file it auto-discovers |
| Progress states | `connecting`, `verifying lighthouse`, `waiting for owner`, `enrolled` | Printed to stderr, one line each, so `--output json` on stdout stays clean |
| Errors | One sentence plus a code | Names what to do next ("ask for a new invite"), never a stack trace, never a token |

## 6. Outbound traffic

Complete list, no exceptions:

| Destination | Port | Purpose | When |
|---|---|---|---|
| Lighthouse public listener | 4243/tcp | bootstrap, enrollment | `lighthouse join`, `join` |
| Peers | 4242/udp | Nebula itself | while the tunnel runs |

No other outbound connection exists. Update checks, telemetry, crash reporting and "anonymous usage statistics" are all absent, and adding one is a constitutional change, not a feature.

## 7. Version matrix

| Component | Supported | Behaviour outside range |
|---|---|---|
| `nebula` / `nebula-cert` | 1.12.x (verified against v1.12.0) | Refuse to start, exit 4, name the detected version |
| Rust toolchain | stable, pinned in `rust-toolchain.toml` | Build-time only |
| SQLite | ≥ 3.35 (for `RETURNING`) | Refuse to start if the embedded library is older |
| OS | Linux x86_64/arm64 and Windows x86_64 | macOS and mobile unbuilt, not unsupported by design |
