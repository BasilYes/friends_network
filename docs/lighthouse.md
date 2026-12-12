# Lighthouse and transfer node

`fnl` runs on a stable public host. It waits for a provider to claim it, then
becomes the network's host-facing control point: it authenticates devices, serves
provider-published encrypted state from a latest-only cache, relays invitation
acceptance over the provider's outbound tunnel, and runs a Nebula lighthouse
instance for the enrolled network. It never decrypts host state and never sees a
raw invite token.

The lighthouse runs as an ordinary user. Its default state lives in
`$XDG_DATA_HOME/friendsnet/lighthouse`, normally
`~/.local/share/friendsnet/lighthouse`, and its Nebula process is a child of the
user service, so no root unit or `nebula_*_command` configuration is needed.

## Install and initialize

```bash
install -m 0755 fnl ~/.local/bin/fnl
fnl init
```

On a terminal, `fnl init` prompts for the instance name, public host, claim port,
transfer port range, Nebula UDP port, and whether to install the user service. It
then:

1. Generates the instance identity, Nebula keypair, single-use claim code, and
   self-signed claim TLS certificate.
2. Writes `nebula_mode: child` to the instance config.
3. Writes `~/.config/systemd/user/friendsnet-lighthouse-<instance>.service` with
   `fnl serve --dir <dir> --nebula-mode child`.
4. Reloads the user manager, enables and starts the service, and enables linger
   best-effort.

The command prints a single-use, one-hour claim URL containing the lighthouse's
claim TLS pin and code. Only the code hash is stored. Share the URL with the
provider administrator over a trusted channel.

Non-interactive setup:

```bash
fnl init --yes --no-service \
  --name lh1 --public-host lh1.example.net \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20100 --udp-port 4242
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; defaults to `$FNL_DIR` or the XDG path. |
| `--name NAME` | Instance name; also sanitized into the user unit name. |
| `--public-host HOST` | Hostname or IP providers and devices use. Required. |
| `--claim-port N` | Claim/tunnel TCP port, default `9443`. |
| `--transfer-start` / `--transfer-end` | Transfer TCP range, default `20000-20100`. |
| `--udp-port N` | Nebula UDP port, default `4242`. |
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

Public listeners:

- claim/tunnel TCP `9443` (mutual TLS; providers connect outbound)
- transfer TCP range `20000-20100` (one port per provider; hosts fetch state
  and enroll here)
- Nebula UDP `4242` (discovery; must be reachable by members)

The operator admin endpoint is loopback-only (`127.0.0.1:9444`). Open the three
public ports in the host or cloud firewall. On Docker hosts, also read the
[container guide](lighthouse-docker.md#firewall), because Docker publishes
through its own iptables chains.

## Approve a claim

While the provider runs `fnd lighthouse claim`, the lighthouse shows the pending
provider and control-plane fingerprint:

```bash
fnl claim ls
fnl claim accept claim_...
fnl claim reject claim_...
fnl status
```

On approval, the lighthouse allocates a transfer port, returns the endpoint and
public Nebula underlay, receives the signed Nebula certificate, CA bundle,
blocklist, and typed configuration over the tunnel, validates it, writes it
atomically, and starts the Nebula instance. Provider-supplied firewall rules are
rejected; the rendered firewall is default-deny with optional ICMP only.

If the provisioned configuration fails validation, the previous configuration
is kept and the error is returned to the provider.

## Host control path

Every transfer connection starts with a length-prefixed, Ed25519-signed
`HostAuth` preamble bound to the provider, network, lighthouse, device key,
purpose, timestamp, and nonce. The lighthouse rejects a missing, stale,
replayed, tampered, or wrong-audience preamble before serving anything.

A `state` request is served only when the provider has published a current entry
for that device key. The lighthouse returns the provider-signed, host-encrypted
envelope verbatim; it does not need the plaintext state. A missing, deleted, or
revoked entry is refused. The response is recorded as an observation (device
key, host ID, served revision, time) and reported to the provider.

An `enroll` request is admitted only when the presented invite hash was
published to this lighthouse and has not expired. While the provider tunnel is
connected, the lighthouse opens one provider stream, relays the opaque encrypted
acceptance, and returns the provider's encrypted reply. Concurrent enrollments
use independent streams. The lighthouse never parses the acceptance or stores
the token. While the provider is offline, enrollment is refused with
`unavailable` and the invite is not consumed.

The cache is latest-only: one entry per device key, one invite table, and the
latest observation per host. Updates are revisioned, validated against the
provider/network binding, and applied atomically. An older revision is ignored;
an equal revision with a different state ID rejects the whole update. The cache
survives a provider outage and a lighthouse restart.

The public listeners apply configurable limits: `claim_rate_limit` attempts per
`claim_rate_window_seconds`, `max_pending_claims`, and
`max_transfer_connections`.

## Persistence, renewal, and revocation

The provider association, transfer port, Nebula key, certificate,
configuration, host cache, invite table, and latest observations persist across
restarts. After enrollment the provider reconnects with its control-plane
identity; no new claim code is needed. On every connection the provider sends a
full per-host resync, then deltas as state, renewals, invites, blocklists, and
endpoints change. Certificate renewal and configuration updates use the same
hot-reload/restart rules as a host.

Either side can revoke. The lighthouse closes the transfer port, stops the
Nebula child, and issues a new claim code. The provider removes the registration,
stops advertising the endpoint, and signals the lighthouse over the tunnel when
it is running:

```bash
fnl revoke                      # operator revocation
fnd lighthouse revoke --id lh_...   # provider revocation
```

## Multiple instances

Run one `fnl` user service per provider/network, each with its own directory,
unit name, claim port, transfer range, and Nebula UDP port. One instance failing
does not affect another:

```bash
fnl init --name lh2 --public-host lh1.example.net \
  --claim-port 9543 --transfer-start 20200 --transfer-end 20250 --udp-port 4342
```

`fnl init` writes `friendsnet-lighthouse-lh2.service`; each unit owns its own
Nebula child.

## Nebula process ownership

`nebula_mode` selects who runs Nebula, in this order:

1. **`--nebula-mode` flag** overrides the config for that run.
2. **`nebula_mode` in `config.json`** (`auto`, `child`, or `systemd`).
3. **`auto` behavior:** configured `nebula_*_command` values win; otherwise a
   running systemd init owns Nebula; otherwise `fnl` supervises a child.

User-service installs write `nebula_mode: child` and pass `--nebula-mode child`
in the unit, so host-wide systemd detection can never steal ownership from the
lighthouse.

- **`child`** — `fnl` starts `nebula -config <dir>/nebula/config.yml`, sends
  `SIGHUP` when a provider publishes an update, and stops the child with
  `SIGTERM` (escalating to `SIGKILL` after a timeout) on revocation and
  shutdown. An unexpected exit is restarted with a 1-second doubling backoff
  capped at 30 seconds, reset after a stable run. The child inherits `fnl`'s
  stdout and stderr. Provisioning keeps `tun` disabled, so no elevated
  capability is needed.
- **`systemd`** — a system-wide deployment unit owns Nebula. Use this only with
  the opt-in root deployment, for example:
  `SYSTEM_WIDE=1 deploy/install.sh` plus the
  `friendsnet-lighthouse-nebula@.service` template.
- **`auto`** — keeps container installs and older deployments working.

`nebula -test` runs automatically when a `nebula` binary is present; otherwise
structural validation is performed. The final `nebula/config.yml` is written
atomically, so a running child always reads a complete file.

## Deployment

- User service (recommended): `fnl init` writes the unit; no root, no system
  user, no `/var/lib/friendsnet` directory.
- Container: see [lighthouse-docker.md](lighthouse-docker.md).
- System-wide: opt in with `SYSTEM_WIDE=1 deploy/install.sh`, then use
  `deploy/systemd/system-wide/friendsnet-lighthouse@.service` and
  `nebula_mode: systemd`.

Open the claim/tunnel TCP port, the transfer TCP range, and the Nebula UDP port
in the host firewall. Do not expose the admin listener.
