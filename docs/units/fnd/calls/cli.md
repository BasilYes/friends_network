# `fnd` CLI

Owner: fnd
Callers: operator
Processes: processes/claim.md, processes/ca-rotation.md, processes/identity-rotation.md, processes/revocation.md

`fnd` is the provider binary. Its CLI initializes the provider, runs the admin
console and lighthouse tunnels, and performs every administrative action. Every
subcommand except `serve` opens the state directory directly: it loads
`config.json` and `master.key`, opens `provider.db`, and applies pending
migrations, exactly as `serve` does. A command therefore works while `serve` is
stopped and takes effect immediately when `serve` is running.

Every subcommand accepts `--dir DIR`; the default is `$FND_DIR` or
`$XDG_DATA_HOME/friendsnet/provider` (normally
`~/.local/share/friendsnet/provider`). Errors print `fnd: <error>` to stderr and
exit `1`; success exits `0`.

## `fnd init`

```bash
fnd init [--dir DIR] [--name NAME] [--password PASSWORD] \
  [--admin-addr ADDR] [--yes]
```

Creates `master.key`, `config.json`, the control-plane identity, the admin
password hash, and the TOTP secret. Defaults: name `friendsnet`, admin address
`127.0.0.1:8444`, admin TLS enabled (`"admin_tls": true`, served with a
self-signed certificate generated on first `serve`), a generated password. It
prints the provider ID, control-plane fingerprint, one-time admin password,
one-time TOTP secret, and next steps including the device `sudo fn join` command. It
never installs, enables, or runs the agent, and it does not touch systemd; the
release bundle installer owns the provider's systemd user unit.
Re-running it against an existing directory keeps the identity and prints the
same next steps; it cannot reprint credentials. A provider directory defaults to
the XDG path above.

## `fnd serve`

```bash
fnd serve [--dir DIR]
```

Validates the configured admin transport; with HTTPS enabled, loads the stored
self-signed admin certificate or generates and saves one when missing, expired,
or its SAN set changed. It prints the provider name, ID, control-plane
fingerprint, and admin URL — `https://` with the certificate fingerprint and SAN
summary, plus a generated/regenerated note, or `http://` with a plaintext
warning when `admin_tls` is `false` — then serves the admin console on the
configured listener, reconnects every registered lighthouse, publishes a
snapshot per host, pushes revisioned updates, receives observations and relay
streams, and runs the renewal maintenance loop. Migrations run here on open.
Plain HTTP is refused on a non-loopback bind unless `admin_public_url` is an
`https://` origin. Transport changes are made in `config.json` and take effect
after restarting `serve`.

## `fnd network`

```bash
fnd network create --name NAME [--groups a,b]
fnd network ls
fnd network show --name NAME
fnd network delete --name NAME
```

- `create` makes a network with random dual-stack prefixes and an active CA.
  Default groups are `admin`, `family`, `friends`.
- `ls` prints name, ID, IPv6 prefix, IPv4 prefix, and revision.
- `show` prints identity, prefixes, groups, revision, and each CA with expiry and
  status.
- `delete` refuses while hosts exist.

## `fnd invite`

```bash
fnd invite create --network NAME [--name HOST] [--groups a,b] [--days N]
fnd invite ls --network NAME
fnd invite revoke --id ID
```

`create` defaults to seven days, requires a registered lighthouse for the
network, prints the invite URL and expiry, and publishes the hash before
returning. `ls` prints ID, expiry, used/revoked flags, and proposed name.
`revoke` revokes by invite ID and deletes the published hash.

## `fnd host`

```bash
fnd host ls [--network NAME] [--json]
fnd host groups --id ID --groups a,b
fnd host revoke --id ID
```

`ls` prints name, host ID, network, groups, addresses, certificate expiry, status
(active, stale, revoked), an expiring warning, last seen, applied revision, and
the transfer endpoint in use. `--json` emits `[]HostStatus`. `groups` reissues the
certificate with the same key, addresses, and new groups. `revoke` adds the
certificate fingerprint to that network's blocklist, deletes the cached entry,
and republishes the network.

## `fnd ca`

```bash
fnd ca ls --network NAME
fnd ca rotate --network NAME
fnd ca retire --network NAME
```

`ls` prints each CA's ID, fingerprint, validity window, and status. `rotate`
creates a successor, keeps the predecessor in the trust bundle, and signs new
certificates with the successor. `retire` is refused while a live host
certificate is signed by the predecessor and names the dependent hosts.

## `fnd lighthouse`

```bash
fnd lighthouse claim --network NAME URL
fnd lighthouse ls [--network NAME]
fnd lighthouse status --id ID
fnd lighthouse revoke --id ID
fnd lighthouse endpoint [--network NAME]
```

`claim` verifies the lighthouse TLS pin, posts the claim code over mutual TLS,
signs the lighthouse's Nebula certificate, stores the registration, and waits
for provisioning. It prints the local registration ID and the instance ID.
`ls` prints the local ID with `instance=...`, network, transfer address,
underlay, and status. `status` prints the stored record as JSON. `revoke` removes
one registration, signals the lighthouse when a tunnel is live, and stops
advertising the endpoint. `endpoint` prints the network's advertised transfer
addresses, one per line.

## `fnd identity`

```bash
fnd identity show
fnd identity rotate
```

`show` prints the control-plane fingerprint. `rotate` generates a new
control-plane key and certificate, revokes every unused invite, publishes the
deletions best-effort, and prints the new fingerprint. Existing lighthouses are
pinned to the old identity and must be re-claimed; agents must receive the new
fingerprint and signing key through a trusted channel.

## `fnd audit`

```bash
fnd audit
```

Prints the latest 200 audit entries as timestamp, actor, action, target, and JSON
details. Private key material is never written to the audit log.

## `fnd backup` / `fnd restore`

```bash
fnd backup --out FILE
fnd restore --in FILE [--dir DIR]
```

`backup` checkpoints the SQLite WAL and writes a mode-`0600` tar.gz containing
`provider.db`, `master.key`, and `config.json`. `restore` refuses a directory
that already has a provider, extracts the archive, opens it, and reports the
restored provider. A database-only copy is unusable because CA, control-plane,
and admin TLS private keys are encrypted with the master key; restoring
`provider.db` with the master key preserves the stored admin TLS certificate and
fingerprint.

## `fnd version`

Prints `fnd <version>` with the version stamped at build time.
