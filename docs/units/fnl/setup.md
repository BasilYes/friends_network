# Lighthouse setup and operation

The lighthouse runs as an ordinary user on a host with a stable public address.
It needs no root and no TUN device: its Nebula children run with TUN disabled.

## Install

```bash
install -m 0755 fnl ~/.local/bin/fnl
```

The host must have a `nebula` binary available for configuration testing and, in
`child` mode, for supervision. The container image embeds a pinned Nebula.

## Initialize

```bash
fnl init --public-host lh1.example.net
```

On a terminal it prompts for the instance name, public host, claim port, transfer
range, UDP range, and whether to install the user unit. Initialization:

1. Generates the instance identity, Nebula keypair, and self-signed claim TLS
   certificate. It does **not** generate a claim code or URL.
2. Writes `nebula_mode: child` when a service is installed.
3. Writes `$XDG_CONFIG_HOME/systemd/user/friendsnet-lighthouse-<name>.service`
   running `fnl serve --dir <dir> --nebula-mode child`.
4. Reloads the user manager, enables and starts the unit, and enables linger
   best-effort.

Non-interactive setup:

```bash
fnl init --yes --no-service \
  --name lh1 --public-host lh1.example.net \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20100 \
  --udp-port-start 6000 --udp-port-end 6100
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; default `$FNL_DIR` or the XDG path. |
| `--name NAME` | Instance name; also the unit-name fragment. |
| `--public-host HOST` | Hostname or IP providers and devices use. Required. |
| `--claim-addr ADDR` | Claim listener address; default `0.0.0.0:<claim-port>`. |
| `--admin-addr ADDR` | Admin listener address; default `127.0.0.1:9444`. |
| `--claim-port N` | Claim/tunnel TCP port; default `9443`. |
| `--transfer-start`, `--transfer-end` | Transfer TCP range; default `20000-20100`. |
| `--udp-port-start`, `--udp-port-end` | Per-binding Nebula UDP range; default `6000-6100`. One end alone collapses the range. |
| `--udp-port N` | Deprecated one-port alias. |
| `--nebula-mode MODE` | `auto`, `child`, or `systemd`; a service install forces `child`. |
| `--yes` | Never prompt. |
| `--service`, `--no-service` | Force or forbid the user unit. |

A user unit cannot bind ports below 1024; initialization rejects them when
installing a service. A unit name collision with a different directory is
refused, so two instances on one account need distinct names.

## Mint a claim URL

```bash
fnl claim code            # one-hour TTL
fnl claim code --ttl 30m
```

The command rotates any previous code, stores only its hash, and prints the
single-use claim URL and expiry. Share it with the provider administrator over a
trusted channel. Mint another code to invite another provider or network. There
is never an automatic code, including at startup or after revocation.

## Run

```bash
fnl serve --dir ~/.local/share/friendsnet/lighthouse --nebula-mode child
```

It serves the claim/tunnel listener, the loopback admin endpoint, every
binding's transfer listener, and every provisioned binding's Nebula process. It
blocks until terminated.

```bash
fnl status
fnl health
systemctl --user status friendsnet-lighthouse-lh1
```

When no provider is bound and no code is active, `serve` logs:

```text
fnl: no provider is bound and no claim code is active; run `fnl claim code` to invite one
```

## Configuration

`config.json` in the state directory holds:

| Key | Meaning |
| --- | --- |
| `name` | Instance name. |
| `public_host` | Address providers and devices use. |
| `claim_addr`, `admin_addr` | Listener addresses. |
| `claim_port` | Claim/tunnel port. |
| `transfer_port_start`, `transfer_port_end` | Transfer range. |
| `udp_port_start`, `udp_port_end` | Per-binding Nebula UDP range. |
| `udp_port` | Deprecated one-port range alias. |
| `claim_require_approval` | Require operator accept/reject for each claim. |
| `claim_rate_limit`, `claim_rate_window_seconds` | Attempt limit for claims and enrollments per remote IP. |
| `max_pending_claims` | Pending-claim ceiling in approval mode. |
| `max_transfer_connections` | Concurrent transfer connections per instance. |
| `nebula_bin` | Nebula binary name or path; default `nebula`. |
| `nebula_mode` | `auto`, `child`, or `systemd`. |
| `nebula_start_command`, `nebula_reload_command`, `nebula_stop_command` | Optional per-binding supervision commands in `auto` mode. |

`--nebula-mode` overrides `nebula_mode` for one run. Service installs pin
`child`, so a host-wide systemd instance never steals supervision. Configured
`nebula_*_command` values run once per binding with `FNL_INSTANCE`, `FNL_DIR`,
`FNL_BINDING`, `FNL_NETWORK`, and `FNL_CONFIG` in the environment.

## Firewall and ports

Open exactly the listeners listed in [state.md](state.md): the claim/tunnel TCP
port, the transfer TCP range, and the Nebula UDP range. Do not open the admin
port. On a container host, read [deploy-docker.md](deploy-docker.md) as well,
because Docker publishes through its own firewall chains.

## Claim a provider

With approval disabled (the default), a valid claim completes immediately:

```bash
fnl claim code
fnd lighthouse claim --network family '<claim-url>'
```

With `claim_require_approval` enabled, restart `fnl serve` after editing the
config, then while the provider waits:

```bash
fnl claim ls
fnl claim accept claim_...
fnl claim reject claim_...
fnl status
```

The provider receives the operator's real decision, including an allocation or
duplicate-network error.

After the claim, the provider opens the binding's tunnel and sends provisioning.
The lighthouse validates it, writes the Nebula material atomically, and starts
the binding's process. If provisioning fails, the previous configuration stays
running and the error is returned to the provider.

## Revocation

Either side can close one binding:

```bash
fnl revoke --id <binding>
fnl revoke --network family
fnl revoke --all
fnd lighthouse revoke --id lh_...
```

The lighthouse closes only that binding's transfer port, stops its Nebula
process, and drops its cache. It never mints a replacement claim code. The
provider removes only that registration and stops advertising the endpoint.

## Multiple bindings

One instance serves several providers and networks. Each claim takes the next
free transfer and UDP port; exhaustion is reported as a claim error. A network is
bound at most once per instance. If one binding's listener, tunnel, or Nebula
process fails, the others keep serving; restart restores every binding it can and
logs the ones it cannot.
