# Lighthouse and transfer node

`fnl` runs on a stable public host. It waits for providers to claim it, then
becomes the network's host-facing control point: it authenticates devices, serves
provider-published encrypted state from a latest-only cache, relays invitation
acceptance over the provider's outbound tunnel, and runs one Nebula lighthouse
instance per enrolled network. It never decrypts host state and never sees a raw
invite token.

One lighthouse instance can serve several providers and networks. Each
provider/network association is an independent binding with its own transfer
port, Nebula UDP port, configuration directory, Nebula process, cache, invite
table, observations, and tunnel.

The lighthouse runs as an ordinary user. Its default state lives in
`$XDG_DATA_HOME/friendsnet/lighthouse`, normally
`~/.local/share/friendsnet/lighthouse`, and its Nebula processes are children of
the user service, so no root unit or `nebula_*_command` configuration is needed.

## Install and initialize

```bash
install -m 0755 fnl ~/.local/bin/fnl
fnl init
```

On a terminal, `fnl init` prompts for the instance name, public host, claim port,
transfer port range, Nebula UDP port range, and whether to install the user
service. It then:

1. Generates the instance identity, Nebula keypair, and self-signed claim TLS
   certificate. It does **not** generate a claim code or URL.
2. Writes `nebula_mode: child` to the instance config.
3. Writes `~/.config/systemd/user/friendsnet-lighthouse-<instance>.service` with
   `fnl serve --dir <dir> --nebula-mode child`.
4. Reloads the user manager, enables and starts the service, and enables linger
   best-effort.

Mint a claim URL only when you are ready to invite a provider:

```bash
fnl claim code            # one-hour TTL
fnl claim code --ttl 30m  # custom TTL
```

The command rotates any previous code, prints the single-use claim URL and its
expiry, and stores only the code hash. Share the URL with the provider
administrator over a trusted channel. Mint another code to invite a second
provider or another network.

Non-interactive setup:

```bash
fnl init --yes --no-service \
  --name lh1 --public-host lh1.example.net \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20100 \
  --udp-port-start 6001 --udp-port-end 6016
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; defaults to `$FNL_DIR` or the XDG path. |
| `--name NAME` | Instance name; also sanitized into the user unit name. |
| `--public-host HOST` | Hostname or IP providers and devices use. Required. |
| `--claim-port N` | Claim/tunnel TCP port, default `9443`. |
| `--transfer-start` / `--transfer-end` | Transfer TCP range, default `20000-20100`. |
| `--udp-port-start` / `--udp-port-end` | Per-binding Nebula UDP range, default `6001-6016`. Setting only one end collapses the range to that port. |
| `--udp-port N` | Deprecated; sets a one-port UDP range. |
| `--nebula-mode MODE` | `auto`, `child`, or `systemd`; service installs force `child`. |
| `--yes` | Never prompt, even on a terminal. |
| `--service` | Install and start the user service without asking. |
| `--no-service` | Do not write a unit or run any systemd command. |

A user service cannot bind ports below 1024. Initialization rejects such ports
with an actionable error when `--service` is selected; choose ports above 1023.

A unit name is derived from the instance name (`friendsnet-lighthouse-<name>`).
If an existing unit already points at a different directory, initialization
refuses and asks for another name.

## Run

The generated user unit runs:

```bash
fnl serve --dir ~/.local/share/friendsnet/lighthouse --nebula-mode child
```

Without a service, run that command in the foreground. Status and health use the
loopback admin endpoint:

```bash
fnl status
fnl health
systemctl --user status friendsnet-lighthouse-lh1
```

When no provider is bound and no claim code is active, `fnl serve` logs the
manual command:

```text
fnl: no provider is bound and no claim code is active; run `fnl claim code` to invite one
```

Public listeners:

- claim/tunnel TCP `9443` (mutual TLS; providers connect outbound)
- transfer TCP range `20000-20100` (one port per binding; hosts fetch state and
  enroll here)
- Nebula UDP range `6001-6016` (one port per binding; must be reachable by
  members)

The operator admin endpoint is loopback-only (`127.0.0.1:9444`). Open the claim
port, the transfer range, and the UDP range in the host or cloud firewall. On
Docker hosts, also read the
[container guide](lighthouse-docker.md#firewall), because Docker publishes
through its own iptables chains.

## Claim a provider

With approval disabled (the default), a valid claim completes immediately:

```bash
fnl claim code            # on the lighthouse
fnd lighthouse claim --network family '<claim-url>'   # on the provider
```

The lighthouse rejects an expired, used, or already-rotated code, and it refuses
a claim for a network that is already bound without disturbing the existing
binding. A successful claim allocates one transfer port and one UDP port, records
the binding, clears the code, and returns the endpoint, underlay, and UDP port.

To confirm each claim manually, set `claim_require_approval` in `config.json` and
restart `fnl serve`. Then while the provider runs `fnd lighthouse claim`, the
lighthouse shows the pending provider and control-plane fingerprint:

```bash
fnl claim ls
fnl claim accept claim_...
fnl claim reject claim_...
fnl status
```

The provider receives the operator's real decision, including an allocation or
duplicate-network error.

After the claim, the lighthouse receives the binding's signed Nebula
certificate, CA bundle, blocklist, and typed configuration over that binding's
tunnel, validates it, writes it atomically under
`nebula/<binding>/`, and starts that binding's Nebula instance. Provider-supplied
firewall rules are rejected; the rendered firewall is default-deny with optional
ICMP only.

If the provisioned configuration fails validation, the previous configuration is
kept and the error is returned to the provider. The provisioned `listen_port`
must match the UDP port allocated to the binding.

## Host control path

Every transfer connection starts with a length-prefixed, Ed25519-signed
`HostAuth` preamble bound to the provider, network, lighthouse, device key,
purpose, timestamp, and nonce. The lighthouse checks it against the binding that
owns the transfer port and rejects a missing, stale, replayed, tampered, or
wrong-audience preamble before serving anything.

A `state` request is served only when the provider has published a current entry
for that device key in that binding. The lighthouse returns the provider-signed,
host-encrypted envelope verbatim; it does not need the plaintext state. A
missing, deleted, or revoked entry is refused. The response is recorded as an
observation (device key, host ID, served revision, time) and reported to that
binding's provider.

An `enroll` request is admitted only when the presented invite hash was
published to that binding and has not expired. While the provider tunnel is
connected, the lighthouse opens one provider stream, relays the opaque encrypted
acceptance, and returns the provider's encrypted reply. Concurrent enrollments
use independent streams. The lighthouse never parses the acceptance or stores
the token. While the provider is offline, enrollment is refused with
`unavailable` and the invite is not consumed.

Each binding's cache is latest-only and isolated: one entry per device key, one
invite table, one revision counter, and the latest observation per host. Updates
are revisioned, validated against the binding's provider/network, and applied
atomically. An older revision is ignored; an equal revision with a different
state ID rejects the whole update. The cache survives a provider outage and a
lighthouse restart.

The public listeners apply configurable limits: `claim_rate_limit` attempts per
`claim_rate_window_seconds`, `max_pending_claims`, and
`max_transfer_connections`.

## Persistence, renewal, and revocation

Each binding's provider association, transfer port, UDP port, Nebula key,
certificate, configuration, host cache, invite table, and latest observations
persist across restarts. A legacy single-binding `state.json` is migrated on
`Open`: the provider becomes one binding with the instance ID as its binding ID,
the old `nebula/` files move under `nebula/<binding>/`, and the state is saved in
the new format.

After enrollment the provider reconnects with its control-plane identity and
identifies the network on each tunnel; no new claim code is needed. On every
connection the provider sends a full per-host resync for that binding, then
deltas as state, renewals, invites, blocklists, and endpoints change. Certificate
renewal and configuration updates use the same hot-reload/restart rules as a
host.

Either side can revoke one binding. The lighthouse closes only that binding's
transfer port, stops its Nebula process, and drops its cache. It never mints a
replacement claim code. The provider removes only that registration, stops
advertising the endpoint, and signals the lighthouse over the tunnel when it is
running:

```bash
fnl revoke --id <binding>        # operator revocation by binding ID
fnl revoke --network family      # or by network name
fnl revoke --all                 # every binding on this instance
fnd lighthouse revoke --id lh_...   # provider revocation of one registration
```

With one binding, bare `fnl revoke` may be used. With several, the operator must
name a binding or pass `--all`.

`fnl status` lists every binding with its provider/network, fingerprint,
transfer port, UDP port, tunnel state, and provisioning state. With no bindings,
it prints the `fnl claim code` guidance.

## Multiple bindings per instance

A single instance can host multiple networks and providers. Each claim allocates
the next free transfer port from `transfer_port_start..transfer_port_end` and the
next free UDP port from `udp_port_start..udp_port_end`. Exhaustion is reported
clearly; widen the range and restart.

The same provider may register the same lighthouse for two of its networks. It
stores a local registration ID per registration and uses the lighthouse instance
ID on the wire, so host authentication and invite payloads stay stable.

A network ID is bound at most once per instance. A second claim for a bound
network is refused without disturbing the first binding.

If one binding's listener, tunnel, or Nebula process fails, the others continue
serving. Restart restores every binding it can and reports the ones it cannot.

## Nebula process ownership

`nebula_mode` selects who runs Nebula, in this order:

1. **`--nebula-mode` flag** overrides the config for that run.
2. **`nebula_mode` in `config.json`** (`auto`, `child`, or `systemd`).
3. **`auto` behavior:** configured `nebula_*_command` values win; otherwise a
   running systemd init owns Nebula; otherwise `fnl` supervises a child.

User-service installs write `nebula_mode: child` and pass `--nebula-mode child`
in the unit, so host-wide systemd detection can never steal ownership from the
lighthouse.

- **`child`** — `fnl` starts one `nebula -config <dir>/nebula/<binding>/config.yml`
  process per binding, sends `SIGHUP` when a provider publishes an update, and
  stops that child with `SIGTERM` (escalating to `SIGKILL` after a timeout) on
  revocation and shutdown. An unexpected exit is restarted with a 1-second
  doubling backoff capped at 30 seconds, reset after a stable run. The child
  inherits `fnl`'s stdout and stderr. Provisioning keeps `tun` disabled, so no
  elevated capability is needed.
- **`systemd`** — one systemd unit per binding owns Nebula. Use this only with
  the opt-in root deployment: `SYSTEM_WIDE=1 deploy/install.sh`, then enable
  `friendsnet-lighthouse-nebula@<binding>.service` for each binding ID shown by
  `fnl status --json`. The template reads
  `/var/lib/friendsnet/lighthouse/nebula/<binding>/config.yml`.
- **`auto`** — keeps container installs and older deployments working.

Configured `nebula_start_command`, `nebula_reload_command`, and
`nebula_stop_command` run once per binding with `FNL_INSTANCE`, `FNL_DIR`,
`FNL_BINDING`, `FNL_NETWORK`, and `FNL_CONFIG` in the environment. One binding's
command failure never stops another binding's process.

`nebula -test` runs automatically when a `nebula` binary is present; otherwise
structural validation is performed. Each final `nebula/<binding>/config.yml` is
written atomically, so a running child always reads a complete file.

## Deployment

- User service (recommended): `fnl init` writes the unit; no root, no system
  user, no `/var/lib/friendsnet` directory.
- Container: see [lighthouse-docker.md](lighthouse-docker.md).
- System-wide: opt in with `SYSTEM_WIDE=1 deploy/install.sh`, then use
  `deploy/systemd/system-wide/friendsnet-lighthouse@.service` and
  `nebula_mode: systemd`.

Open the claim/tunnel TCP port, the transfer TCP range, and the Nebula UDP range
in the host firewall. Do not expose the admin listener.
