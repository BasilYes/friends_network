# Provider administration

`fnd` is the self-hosted provider. It owns per-network CAs, invite tokens, host
inventory, renewal, revocation, CA rotation, audit, and lighthouse registrations.
It binds administration and the device API to loopback and never requires an
inbound public port.

## Initialize

```bash
sudo install -d -m 0700 -o friendsnet -g friendsnet /var/lib/friendsnet/provider
sudo -u friendsnet fnd init --dir /var/lib/friendsnet/provider --name "Alice"
```

Save the printed provider ID, control-plane fingerprint, admin password, and
TOTP secret. The master key is written to
`/var/lib/friendsnet/provider/master.key` with mode `0600`; it is not stored in
the database. You can instead supply it at startup with
`FRIENDSNET_MASTER_KEY=<base64 32-byte key>`.

The default listeners are:

- admin `http://127.0.0.1:8444`
- device API `https://127.0.0.1:8443` (TLS with the provider control-plane
  certificate; only reachable through a transfer endpoint)

## Run

```bash
fnd serve --dir /var/lib/friendsnet/provider
```

On startup the provider reconnects every registered lighthouse outbound. Use SSH
or a private VPN for remote administration; the admin UI is never forwarded
through a transfer endpoint.

## Networks and CAs

```bash
fnd network create --dir /var/lib/friendsnet/provider --name family --groups admin,friends,family
fnd network ls
fnd network show --name family
fnd ca ls --network family
fnd ca rotate --network family
fnd ca retire --network family
```

A network gets a random IPv6 ULA `/64` and a random IPv4 `/24` at creation.
Invites are refused until the network has at least one registered lighthouse.
Deleting a network with active hosts is refused.

CA rotation creates a successor, keeps the predecessor in the trust bundle, and
signs new certificates with the successor. Retirement is refused while a live
host certificate is signed by the predecessor and lists the dependent hosts.

## Invites

```bash
fnd invite create --network family --name alice-laptop --groups friends --days 7
fnd invite ls --network family
fnd invite revoke --id inv_...
```

Only the SHA-256 hash of the token is stored. The printed URL contains the
transfer endpoint list, provider ID, control-plane fingerprint, CA fingerprint,
network, token, and optional proposed name/groups.

## Hosts

```bash
fnd host ls --network family
fnd host ls --json
fnd host groups --id host_... --groups friends,admin
fnd host revoke --id host_...
```

Changing groups reissues the certificate with the same public key and addresses;
the agent applies it on the next poll. Revocation adds the certificate
fingerprint to that network's blocklist only.

A host is shown as stale after `stale_after_seconds` without a health report
(default `7200`). Set it in the provider `config.json` alongside
`cert_lifetime_days`, `ca_expiry_days`, and `expiry_warn_days`.

## Lighthouse management

```bash
fnd lighthouse claim --network family 'friendsnet-lighthouse://claim?host=lh1.example.net&port=9443&pin=sha256%3A...&code=...'
fnd lighthouse ls
fnd lighthouse status --id lh_...
fnd lighthouse endpoint --network family
fnd lighthouse revoke --id lh_...
```

The claim command connects outbound, verifies the lighthouse's TLS pin, submits
the one-time code, waits for operator confirmation, signs the lighthouse's
Nebula certificate, and provisions it over the tunnel. A provider can register
multiple lighthouses; all advertised endpoints appear in invites and state.

## Audit and versioning

```bash
fnd audit
```

Audit entries include actor, time, target, and result for logins, networks, CAs,
invites, enrollments, renewals, revocations, and lighthouse claims. Private key
material is never written to audit or invitations.

The API version is advertised at `GET /v1/version` and in invites/state.
Incompatible agents receive `incompatible_version` with the supported version.

## Backup and restore

```bash
fnd backup --dir /var/lib/friendsnet/provider --out provider-$(date +%F).tar.gz
fnd restore --dir /var/lib/friendsnet/provider-restored --in provider-2026-12-08.tar.gz
```

The archive contains the SQLite database (checkpointed), the master key, and the
config. Treat it as a secret. Restoring on a clean host preserves networks, CAs,
host inventory, and lighthouse registrations.
