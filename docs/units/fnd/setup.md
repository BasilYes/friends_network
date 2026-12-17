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
| `--admin-addr ADDR` | Admin listener address; default `127.0.0.1:8444`, served over HTTPS by default. |
| `--yes` | Never prompt. |

Initialization writes `"admin_tls": true` into `config.json` so the default
transport is explicit. It prints the provider ID, control-plane fingerprint,
admin password, and TOTP secret once. Save them; the password is stored only as
a hash. The master key is written to `master.key` with mode `0600`. It also
prints the device-side `sudo fn join` command; it never installs, enables, or runs
the agent.

Re-running against an initialized directory keeps its identity and prints the
same next steps.

## Admin transport and certificate

The administration listener is configured only through `config.json`; switch
transport modes by editing the file and restarting the user service. It serves
HTTPS by default, including for configurations written before `admin_tls`
existed.

| Key | Default | Meaning |
| --- | --- | --- |
| `admin_addr` | `127.0.0.1:8444` | Admin listener bind address. |
| `admin_tls` | `true` (also when omitted) | Serve HTTPS with a stored self-signed certificate. Explicit `false` serves plain HTTP subject to the plaintext boundary below. |
| `admin_tls_hosts` | empty | Additional DNS names or IP literals added to the admin certificate SANs. |
| `admin_public_url` | empty | External console origin when an HTTPS reverse proxy fronts the provider. Must be an absolute `https://host` origin with no userinfo, query, fragment, or non-root path. |

With provider TLS enabled, or when `admin_public_url` names an `https://` origin,
console responses include `Strict-Transport-Security: max-age=31536000` and the
session cookie carries `Secure`. Loopback plain HTTP without an HTTPS public URL
sends neither. The provider does not trust `X-Forwarded-Proto`,
`X-Forwarded-Host`, or `Forwarded`; set `admin_public_url` when a proxy
terminates TLS.

### Self-signed certificate

With HTTPS enabled, the provider generates an ECDSA P-256 self-signed
certificate valid for one year and stores it in `provider.db`. The private key
is encrypted with the master key using the same AES-256-GCM envelope as the CA
and control-plane keys, so a database-only backup cannot use it. `fnd serve`
reuses the stored certificate while it parses, is valid, and its stored SAN set
matches the current configuration; it regenerates and replaces the certificate
when the certificate is missing, expired, or the SAN set changed.

The SAN set is normalized (lowercase DNS, canonical IPs, sorted and
deduplicated) and covers:

- `localhost`, `127.0.0.1`, and `::1`;
- the OS hostname;
- `public_name` when configured;
- the literal `admin_addr` host when it is a specific name or IP (not empty or a
  wildcard);
- every local interface unicast IP address, so LAN/VPN IP connects match;
- every entry in `admin_tls_hosts`.

`fnd serve` prints the certificate SHA-256 fingerprint, the SAN summary, and
whether the certificate was generated or regenerated. Compare the printed
fingerprint against the browser's certificate warning before accepting the
self-signed certificate. Because automatic SANs include interface addresses,
network changes regenerate the certificate on the next restart and print a new
fingerprint; configure `admin_tls_hosts` when fixed names or IPs are required.

### Plaintext boundary

Plain HTTP (`admin_tls: false`) is allowed in only two cases:

1. `admin_addr` binds a loopback address: `127.0.0.1`, `::1`, another loopback
   IP literal, or `localhost`.
2. `admin_addr` binds a non-loopback address (for example a VPN or LAN
   interface, or a wildcard) and `admin_public_url` is an `https://` origin,
   documenting the TLS-terminating reverse proxy in front of the provider.

A wildcard bind without a specific loopback host counts as non-loopback. A
non-loopback plaintext bind without a valid `admin_public_url` is refused at
startup. `admin_public_url` is always validated as an `https://` origin even
when provider TLS is enabled.

### Reverse proxy examples

For a proxy on the same machine, keep the listener on loopback:

```json
{
  "admin_addr": "127.0.0.1:8444",
  "admin_tls": false,
  "admin_public_url": "https://console.example.com"
}
```

Caddy terminates TLS and proxies to the plaintext loopback listener:

```caddyfile
console.example.com {
    reverse_proxy 127.0.0.1:8444
}
```

nginx with an existing certificate:

```nginx
server {
    listen 443 ssl;
    server_name console.example.com;
    ssl_certificate     /etc/ssl/console.example.com.crt;
    ssl_certificate_key /etc/ssl/console.example.com.key;
    location / {
        proxy_pass http://127.0.0.1:8444;
    }
}
```

For a reverse proxy that reaches the provider over a VPN or private interface,
bind the provider listener to that interface and still set the external HTTPS
origin:

```json
{
  "admin_addr": "10.8.0.5:8444",
  "admin_tls": false,
  "admin_public_url": "https://console.example.com"
}
```

The external browser uses `https://console.example.com`; state-changing origin
checks expect that configured origin, responses carry HSTS, and session cookies
are `Secure`. Switching a browser back from HTTPS/HSTS to plain loopback HTTP
may require clearing the browser's HSTS entry for the host or continuing to use
the configured proxy URL.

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

Without a unit, run that in the foreground. Startup validates the admin
transport, prints the provider identity, control-plane fingerprint, and the admin
URL — `https://` with the self-signed certificate fingerprint and SAN summary, or
`http://` with a plaintext warning when TLS is disabled — then serves the console
over the configured listener, reconnects every registered lighthouse, publishes
a snapshot per host, pushes revisioned deltas, receives observations and relay
streams, and runs renewal. Migrations apply on open. Editing
`admin_tls`/`admin_tls_hosts`/`admin_public_url`/`admin_addr` takes effect after
restarting the service.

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
sudo fn join <invite-url> --expected-cp <fingerprint> --expected-ca <ca-fingerprint>
```

The console can perform the same network, claim, and invite actions in a
browser, and it is the only way to see a freshly created invite link once.

## Backup

```bash
fnd backup --out ~/provider-$(date +%F).tar.gz
```

The archive contains `provider.db` (WAL checkpointed, including the stored admin
TLS certificate and its master-key-encrypted private key), `master.key`, and
`config.json`, with mode `0600`. It is a secret. Restore into a clean directory:

```bash
fnd restore --dir ~/.local/share/friendsnet/provider-restored \
  --in ~/provider-2026-12-08.tar.gz
```

A database-only copy cannot decrypt CA, control-plane, or admin TLS keys. Back
up the master key with the database or the backup is unusable. Restoring with
the same master key and transport configuration preserves the admin certificate
and its fingerprint.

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

Existing configurations without an `admin_tls` key switch from plain HTTP to
HTTPS on the next restart and generate a stored self-signed certificate on the
first `fnd serve`. Accept the new `https://` URL and verify the printed
certificate fingerprint, or set `"admin_tls": false` in `config.json` (plus a
valid `https://` `admin_public_url` if the listener is non-loopback) and restart
to keep plain HTTP.

## System-wide deployment

There is no system-wide provider deployment or root-owned provider unit; use
the user service above.
