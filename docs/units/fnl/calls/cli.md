# `fnl` CLI

Owner: fnl
Callers: operator
Processes: processes/claim.md, processes/revocation.md

`fnl` is the lighthouse binary. Its CLI runs the service, mints and resolves
claims, and revokes bindings. Commands that inspect or change a running instance
go through the loopback admin endpoint; `serve` works with the directory
directly and initializes state on its first run.

Every command accepts `--dir DIR`; the default is `$FNL_DIR` or
`$XDG_DATA_HOME/friendsnet/lighthouse` (normally
`~/.local/share/friendsnet/lighthouse`), so precedence is `--dir` > `$FNL_DIR`
> XDG. On any error the command prints `fnl: <error>` to stderr and exits `1`.
Success exits `0`.

There is no initialization subcommand and no setup prompt. Configuration comes
from a hand-written `config.json` in the directory.

## `fnl serve`

```bash
fnl serve [--dir DIR] [--nebula-mode auto|child|systemd]
```

Loads `config.json` and starts the claim/tunnel listener, the loopback admin
listener, every binding's transfer listener, and every provisioned binding's
Nebula supervision. It logs the instance ID, listener addresses, and existing
bindings, then blocks until `SIGTERM` or interrupt. With no binding and no
active claim code it logs the `fnl claim code` guidance.

On a directory with no `state.json`, `serve` atomically creates only `state.json`
with the instance identity, Nebula keypair, and self-signed claim TLS
certificate. It never creates a claim code or URL and never rewrites
`config.json`. A subsequent `serve` reuses the existing state.

When `config.json` is missing or invalid, `serve` exits with an actionable error
that names the config path and shows a minimal example such as
`{"public_host": "lh.example.net"}`. `ApplyDefaults` supplies the remaining
values. No state is created in that case.

Other local commands that encounter missing state report that the instance is
not initialized and must be started with `fnl serve`; they never create keys or
state.

## `fnl status`

```bash
fnl status [--dir DIR] [--json]
```

Prints instance identity, public host, UDP range, claim readiness and expiry,
approval mode, every binding (provider, network, transfer address, UDP port,
tunnel online, provisioning state), and pending claims. It reads the admin
endpoint; when that is unreachable it falls back to reading existing on-disk
state. Before the first `fnl serve`, it reports that the instance is not
initialized and writes nothing.

## `fnl health`

```bash
fnl health [--dir DIR]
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
fnl revoke [--dir DIR] [--id BINDING | --network NAME | --all]
```

Closes one binding by ID or network name, or every binding with `--all`. With a
single binding, no selector is required. With several, a selector is required and
the command reports one instead of guessing. Revocation stops the Nebula process,
closes the transfer listener, and removes the binding; it never mints a
replacement claim code.

## `fnl version`

Prints `fnl <version>` with the version stamped at build time.
