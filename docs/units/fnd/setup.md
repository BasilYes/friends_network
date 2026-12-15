# Provider setup and operation

The provider is an unprivileged user service. It needs no root, no inbound public
port, and no system-wide install.

## Install

The release bundle is self-contained. Extract it and run its installer as the
user that will own the provider:

```bash
tar xzf friendsnet-linux-amd64.tar.gz
cd friendsnet-linux-amd64
./install.sh fnd
```

The installer places `fnd` under the user prefix (`~/.local/bin/fnd` by
default), renders `friendsnet-provider.service` into
`$XDG_CONFIG_HOME/systemd/user` (normally `~/.config/systemd/user`), reloads the
user manager, enables the unit without starting it, and enables linger
best-effort. Run `./install.sh` with no arguments on a terminal to choose
components interactively, or pass positional components or
`--components fnd,fnl`.

Relevant installer options:

| Option | Meaning |
| --- | --- |
| `--prefix DIR` | User binary prefix; default `~/.local`. |
| `--provider-dir DIR` | Data directory rendered into the unit; default `$FND_DIR` or the XDG path. |

Use the same directory with `fnd init --dir DIR` (or `FND_DIR`). The provider is
never installed by root; running the installer as root accepts only `fn`.
Selecting `fnl` in the same invocation warns when no Nebula executable is found.

The installer never starts the service. Initialize the provider first, then
start `friendsnet-provider.service` with `systemctl --user start`.

## Initialize

On a terminal, `fnd init` prompts for the provider name, data directory, admin
address, and password generation:

```bash
fnd init
```

Scripted initialization is deterministic and never prompts:

```bash
fnd init --yes --name "Alice" --password "$ADMIN_PASSWORD"
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; default `$FND_DIR` or the XDG path. |
| `--name NAME` | Provider display name. |
| `--password PASSWORD` | Admin password; generated when omitted. |
| `--admin-addr ADDR` | Loopback admin listener; default `127.0.0.1:8444`. |
| `--yes` | Never prompt. |

Initialization prints the provider ID, control-plane fingerprint, admin password,
and TOTP secret once. Save them; the password is stored only as a hash. The
master key is written to `master.key` with mode `0600`. It also prints the
device-side `fn join` command and the command to start the agent service; it
never installs or runs the agent.

Re-running against an initialized directory keeps its identity and prints the
same next steps.

## Run

With the installer-written user unit, initialize first, then start it:

```bash
fnd init --dir ~/.local/share/friendsnet/provider
systemctl --user start friendsnet-provider.service
```

The service runs:

```bash
fnd serve --dir ~/.local/share/friendsnet/provider
```

Without a unit, run that in the foreground. Startup prints the provider identity,
fingerprint, and admin URL, then serves the console, reconnects every registered
lighthouse, publishes a snapshot per host, pushes revisioned deltas, receives
observations and relay streams, and runs renewal. Migrations apply on open.

The default data directory is `$XDG_DATA_HOME/friendsnet/provider`, normally
`~/.local/share/friendsnet/provider`. `FND_DIR` and `--dir` override it.

The user unit is written to `$XDG_CONFIG_HOME/systemd/user/friendsnet-provider.service`
(normally `~/.config/systemd/user/`). It runs as the installing user with
`UMask=0077`, `NoNewPrivileges=true`, and `PrivateTmp=true`. Enabling linger lets
it start at boot without an interactive login:

```bash
loginctl enable-linger "$USER"
```

If the user manager is unreachable, the installer keeps the unit file and prints
the `systemctl --user` commands to run manually. The installer refuses to
overwrite an existing unit that serves another data directory and reports the
directory that unit serves.

## Environment

| Variable | Purpose |
| --- | --- |
| `FND_DIR` | Default state directory when `--dir` is absent. |
| `FRIENDSNET_MASTER_KEY` | Base64 32-byte master key value, used instead of `master.key`. |

No other environment variable changes provider behavior.

## First steps

```bash
fnd network create --name family
fnd lighthouse claim --network family 'friendsnet-lighthouse://claim?...'
fnd invite create --network family
# on the device:
fn join <invite-url> --expected-cp <fingerprint> --expected-ca <ca-fingerprint>
```

The console can perform the same network, claim, and invite actions in a
browser, and it is the only way to see a freshly created invite link once.

## Backup

```bash
fnd backup --out ~/provider-$(date +%F).tar.gz
```

The archive contains `provider.db` (WAL checkpointed), `master.key`, and
`config.json`, with mode `0600`. It is a secret. Restore into a clean directory:

```bash
fnd restore --dir ~/.local/share/friendsnet/provider-restored \
  --in ~/provider-2026-12-08.tar.gz
```

A database-only copy cannot decrypt CA or control-plane keys. Back up the
master key with the database or the backup is unusable.

## Upgrade and rollback

Re-run the bundle installer with the same component selection and options, then
restart the user service:

```bash
./install.sh fnd
systemctl --user restart friendsnet-provider.service
```

Migrations run on the next open. Roll back with the previous binary and, if the
schema changed, a pre-upgrade backup. Restore a backup rather than running an
older binary against a newer database.

## System-wide deployment

There is no system-wide provider deployment or root-owned provider unit; use
the user service above.
