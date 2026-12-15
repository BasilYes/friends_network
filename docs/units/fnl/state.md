# Lighthouse state

The lighthouse is file-based. It has no SQL database: one process owns a
directory containing `config.json`, `state.json`, and one Nebula configuration
directory per binding.

## Directory

| Path | Mode | Contents |
| --- | --- | --- |
| `config.json` | `0600` | Hand-written instance configuration (see [setup.md](setup.md#configuration)). |
| `state.json` | `0600` | Instance identity, TLS material, claim code hash, bindings, and each binding's cache. Created atomically by the first `fnl serve`; contains private keys, so treat it as a secret. |
| `nebula/<binding>/config.yml` | `0600` | Rendered Nebula configuration for that binding. |
| `nebula/<binding>/ca.crt` | `0600` | Trust bundle supplied by the provider. |
| `nebula/<binding>/host.crt` | `0600` | The lighthouse's certificate in that network. |
| `nebula/<binding>/host.key` | `0600` | The instance Nebula private key copied for that process. |
| `nebula/<binding>/blocklist.txt` | `0600` | Revoked certificate fingerprints. |
| `data/` | `0700` | Instance data directory reserved for runtime files. |

`config.json` is supplied by the operator. When `state.json` is missing, the
first `fnl serve` generates the identity keypair, Nebula keypair, and
self-signed claim TLS certificate and creates only `state.json` atomically. It
never creates a claim code or overwrites `config.json`. Other commands never
create state; they report that the instance is not initialized and must be
started with `fnl serve`.

`state.json` and configuration files are written atomically. A staged
`.stage-*` directory may exist briefly during provisioning.

## `state.json`

Top level:

- `instance_id` — stable `lh_...` instance ID, used on the wire everywhere.
- `name`, `identity_pubkey`, `identity_priv_pem` — operator identity.
- `nebula_pubkey`, `nebula_priv_pem` — the instance's Nebula keypair.
- `tls_cert_pem`, `tls_key_pem`, `tls_pin` — the self-signed claim listener
  certificate and the pin providers verify.
- `claim_code_hash`, `claim_code_expiry` — at most one active claim code; only
  its hash is stored.
- `bindings[]` — one entry per provider/network association.

Each binding records:

- local binding ID, provider ID and name, network ID and name,
- control-plane fingerprint from the claim certificate,
- transfer port and transfer address,
- UDP port,
- claim ID, approval time,
- provisioning flag and last-provision time,
- a latest-only cache.

Each cache holds:

- `revision` — the latest applied network revision,
- `entries` — one `HostEntry` per device key,
- `invites` — one token hash and expiry per published invite,
- `observations` — the latest fetch observation per host ID.

There is no history: a newer entry replaces the older one, a snapshot replaces
the tables, and the cache survives provider outages and lighthouse restarts.

## Ports and listeners

| Listener | Default | Exposure | Purpose |
| --- | --- | --- | --- |
| Claim/tunnel TCP | `9443` | public | Provider claims and provider tunnels. |
| Transfer TCP | `20000-20100` | public | One port per binding; host state and enrollment. |
| Nebula UDP | `6000-6100` | public | One port per binding; Nebula discovery for that binding. |
| Admin HTTP | `127.0.0.1:9444` | loopback only | Operator status, claim decisions, revoke. |

Each claim allocates the next free transfer and UDP port. The transfer address
and the Nebula underlay both use `public_host` and the allocated port, so port
numbers cannot be remapped independently. Open the three public ranges in the
host firewall and leave the admin port closed.

Bootstrap-style state has no sessions: the admin endpoint is unauthenticated and
must stay loopback-only. Pending claims and tunnel-online flags live in memory
and do not survive a restart; stored bindings and caches do.

## Nebula material

Provisioning renders, per binding:

- `am_lighthouse: true` with a 60-second interval,
- `listen.port` equal to the binding's allocated UDP port,
- `tun.disabled: true`, so no TUN device or elevated capability is needed,
- the static host map built from the network's lighthouses and underlays,
- a default-deny firewall with outbound allowed and inbound ICMP only.

Provider-supplied firewall rules, paths, DNS, hooks, and unsafe routes are not
part of the provisioning payload and cannot be added. The final `config.yml` is
written atomically after a staged `nebula -test` when a Nebula binary is
available.

## Concurrency

Exactly one `fnl serve` process owns a directory: it binds the configured ports,
creates missing `state.json`, and writes state updates. A second process on the
same directory conflicts on the ports and on state writes. Administrative
commands (`health`, `claim ls|accept|reject`, `revoke`) talk to that process over
the loopback admin endpoint instead of opening the state themselves. `fnl serve`
is the only command that creates state; `fnl status` falls back to reading
existing on-disk state when the admin endpoint is unreachable and never writes
state.

## Backup

Stop `fnl serve`, then copy the whole directory (at minimum `state.json`,
`config.json`, and `nebula/`). The state contains the instance identity and
Nebula private keys, so store the copy as a secret. Restoring into a fresh
directory restores the bindings and their caches; the claim listener certificate
and pin also return, so existing provider registrations keep working.
