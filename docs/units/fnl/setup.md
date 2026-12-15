# Lighthouse setup and operation

The lighthouse runs as an ordinary user on a host with a stable public address.
It needs no root and no TUN device: its Nebula children run with TUN disabled.

## Install

The host should have a `nebula` binary available for configuration testing and,
in `child` mode, for supervision. The container image embeds a pinned Nebula.
The installer warns when no Nebula executable is found but still installs the
lighthouse binary and unit.

The release bundle is self-contained. Extract it and install `fnl` as the user
that will own the lighthouse:

```bash
tar xzf friendsnet-linux-amd64.tar.gz
cd friendsnet-linux-amd64
./install.sh fnl --lighthouse-name lh1
```

The installer places `fnl` under the user prefix (`~/.local/bin/fnl` by
default), renders `friendsnet-lighthouse-<name>.service` into
`$XDG_CONFIG_HOME/systemd/user` (normally `~/.config/systemd/user`) with the
instance directory and `--nebula-mode child`, reloads the user manager, enables
the unit without starting it, and enables linger best-effort. On a terminal it
prompts for the instance name when `--lighthouse-name` is absent.

Relevant installer options:

| Option | Meaning |
| --- | --- |
| `--prefix DIR` | User binary prefix; default `~/.local`. |
| `--lighthouse-name NAME` | Instance name; sanitized into the unit name. Default `lighthouse`. |
| `--lighthouse-dir DIR` | Data directory rendered into the unit; default `$FNL_DIR` or the XDG path. |
| `--nebula-bin PATH` | Nebula executable for the missing-Nebula check; default `$NEBULA_BIN`, `command -v nebula`, then `/usr/bin/nebula`. |

Use the same directory with `fnl --dir DIR` (or `FNL_DIR`). The installer never
starts the service, and it refuses to overwrite an existing unit that serves
another data directory.

## Configure

Write `config.json` in the data directory by hand. A minimal file is:

```json
{"public_host": "lh1.example.net"}
```

`ApplyDefaults` fills in the instance name, listener addresses, claim port,
transfer range, and Nebula UDP range. The full set of keys is documented under
[Configuration](#configuration) below.

There is no initialization command and no setup prompt. `fnl serve` generates
the instance identity, Nebula keypair, and self-signed claim TLS certificate on
its first run when `state.json` is absent. It does **not** generate a claim code
or URL. Other commands report that the instance is not initialized and never
create keys or state.

## Run

After writing `config.json`, start the installed user unit:

```bash
systemctl --user start friendsnet-lighthouse-lh1
```

or run the binary in the foreground:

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

## Mint a claim URL

```bash
fnl claim code            # one-hour TTL
fnl claim code --ttl 30m
```

The command rotates any previous code, stores only its hash, and prints the
single-use claim URL and expiry. Share it with the provider administrator over a
trusted channel. Mint another code to invite another provider or network. There
is never an automatic code, including at startup or after revocation.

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

The installer's user unit passes `--nebula-mode child`, so Nebula is supervised
as a child process by default. `--nebula-mode` overrides `nebula_mode` for one
run. Configured `nebula_*_command` values run once per binding with
`FNL_INSTANCE`, `FNL_DIR`, `FNL_BINDING`, `FNL_NETWORK`, and `FNL_CONFIG` in
the environment.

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

## Upgrade

Re-run the bundle installer with the same instance name and lighthouse directory,
then restart the unit:

```bash
./install.sh fnl --lighthouse-name lh1 --lighthouse-dir ~/.local/share/friendsnet/lighthouse
systemctl --user restart friendsnet-lighthouse-lh1
```

Existing `config.json` and state continue to work.
