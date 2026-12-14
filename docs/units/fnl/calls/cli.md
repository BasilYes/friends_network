# `fnl` CLI

Owner: fnl
Callers: operator
Processes: processes/claim.md, processes/revocation.md

`fnl` is the lighthouse binary. Its CLI initializes an instance, runs the
service, mints and resolves claims, and revokes bindings. Commands that inspect
or change a running instance go through the loopback admin endpoint; `init` and
`serve` act on the directory directly.

Every command accepts `--dir DIR`; the default is `$FNL_DIR` or
`$XDG_DATA_HOME/friendsnet/lighthouse` (normally
`~/.local/share/friendsnet/lighthouse`). On any error the command prints
`fnl: <error>` to stderr and exits `1`. Success exits `0`.

## `fnl init`

Creates the instance identity, Nebula keypair, and self-signed claim TLS
certificate. It never mints a claim code.

```bash
fnl init --public-host HOST [flags]
fnl init --yes --no-service --name lh1 --public-host lh1.example.net \
  --claim-port 9443 --transfer-start 20000 --transfer-end 20100 \
  --udp-port-start 6001 --udp-port-end 6016
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory. |
| `--name NAME` | Instance name; sanitized into the user unit name. Default `lighthouse`. |
| `--public-host HOST` | Hostname or IP providers and devices use. Required. |
| `--claim-addr ADDR` | Claim listener address; default `0.0.0.0:<claim-port>`. |
| `--admin-addr ADDR` | Admin listener address; default `127.0.0.1:9444`. |
| `--claim-port N` | Claim/tunnel TCP port; default `9443`. |
| `--transfer-start N`, `--transfer-end N` | Transfer TCP range; default `20000-20100`. |
| `--udp-port-start N`, `--udp-port-end N` | Per-binding Nebula UDP range; default `6001-6016`. Setting only one end collapses the range to that port. |
| `--udp-port N` | Deprecated alias for a one-port UDP range; cannot be combined with the range flags. |
| `--nebula-mode MODE` | `auto`, `child`, or `systemd`. A service install forces `child`. |
| `--yes` | Never prompt. |
| `--service` | Write and start a systemd user unit. |
| `--no-service` | Do not write a unit or run systemd. |

On a terminal it prompts for the name, public host, claim port, port ranges, and
service install. A service install rejects any port below 1024, because a user
unit cannot bind it. It prints the instance ID, TLS pin, UDP range, and the next
steps (`fnl serve`, `fnl claim code`, and the provider's claim command).

## `fnl serve`

```bash
fnl serve [--dir DIR] [--nebula-mode auto|child|systemd]
```

Starts the claim/tunnel listener, the loopback admin listener, every binding's
transfer listener, and every provisioned binding's Nebula supervision. It logs
the instance ID, listener addresses, and existing bindings, then blocks until
`SIGTERM` or interrupt. With no binding and no active claim code it logs the
`fnl claim code` guidance.

## `fnl status`

```bash
fnl status [--json]
```

Prints instance identity, public host, UDP range, claim readiness and expiry,
approval mode, every binding (provider, network, transfer address, UDP port,
tunnel online, provisioning state), and pending claims. It reads the admin
endpoint; when that is unreachable it falls back to the on-disk state.

## `fnl health`

```bash
fnl health
```

Calls the loopback admin `/status` endpoint with a five-second timeout and exits
zero only on `200`. It never falls back to local state, so a dead `serve`
process is unhealthy. This is the container health check.

## `fnl claim code|ls|accept|reject`

```bash
fnl claim code [--ttl 1h]
fnl claim ls
fnl claim accept ID
fnl claim reject ID
```

- `code` rotates the active claim code and prints the single-use claim URL and
  expiry. Default TTL is one hour.
- `ls` lists pending claims awaiting operator approval: ID, provider, network,
  fingerprint, and creation time.
- `accept` creates the binding and answers the waiting provider.
- `reject` clears the claim code and refuses the provider.

These commands require a running `fnl serve`; they call the admin endpoint.

## `fnl revoke`

```bash
fnl revoke [--id BINDING | --network NAME | --all]
```

Closes one binding by ID or network name, or every binding with `--all`. With a
single binding, no selector is required. With several, a selector is required and
the command reports one instead of guessing. Revocation stops the Nebula process,
closes the transfer listener, and removes the binding; it never mints a
replacement claim code.

## `fnl version`

Prints `fnl <version>` with the version stamped at build time.
