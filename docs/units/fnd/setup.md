# Provider setup and operation

The provider is an unprivileged user service. It needs no root, no inbound public
port, and no system-wide install.

## Install

```bash
install -m 0755 fnd ~/.local/bin/fnd
```

The release bundle installs it under a prefix instead; `deploy/install.sh`
copies `fnd`, `fn`, and `fnl` from `SRC` (default `dist`, or `bin` after
`make build`) into `$PREFIX/bin`.

## Initialize

On a terminal, `fnd init` prompts for the provider name, data directory, admin
address, and password generation, then offers to install a systemd user unit:

```bash
fnd init
```

Scripted initialization is deterministic and never prompts:

```bash
fnd init --yes --name "Alice" --password "$ADMIN_PASSWORD" --no-service
```

| Flag | Meaning |
| --- | --- |
| `--dir DIR` | State directory; default `$FND_DIR` or the XDG path. |
| `--name NAME` | Provider display name. |
| `--password PASSWORD` | Admin password; generated when omitted. |
| `--admin-addr ADDR` | Loopback admin listener; default `127.0.0.1:8444`. |
| `--yes` | Never prompt. |
| `--service` | Install and start the user unit without asking. |
| `--no-service` | Write no unit and run no systemd command. |

Initialization prints the provider ID, control-plane fingerprint, admin password,
and TOTP secret once. Save them; the password is stored only as a hash. The
master key is written to `master.key` with mode `0600`.

Re-running against an initialized directory keeps its identity and only offers
the service step. Installing the service refuses to overwrite a
`friendsnet-provider.service` unit that points at another data directory.

## Run

With the user unit, the service runs:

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

If the user manager is unreachable, `fnd init` keeps the unit file and prints the
`systemctl --user` commands to run manually.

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

Stop the user service, replace the binary, start it again; migrations run on the
next open. Roll back with the previous binary and, if the schema changed, a
pre-upgrade backup. Restore a backup rather than running an older binary against
a newer database.

## System-wide opt-in

The legacy root-owned shape remains available:

```bash
SYSTEM_WIDE=1 sudo deploy/install.sh
```

That installs `deploy/systemd/system-wide/friendsnet-provider.service`, creates
the `friendsnet` system user, and requires
`fnd init --dir /var/lib/friendsnet/provider`. It is not the default.
