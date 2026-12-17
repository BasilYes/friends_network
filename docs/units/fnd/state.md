# Provider state

The provider's directory holds one SQLite database, the master key, and the
configuration. Every component fact that matters for backup, concurrency, and
key safety is here.

## Directory

| Path | Mode | Contents |
| --- | --- | --- |
| `config.json` | `0600` | Provider name, admin address, admin TLS transport options (`admin_tls`, `admin_tls_hosts`, `admin_public_url`), certificate lifetime, CA expiry, expiry warning window, stale threshold. No secrets. |
| `provider.db` | `0600` | SQLite database in WAL mode. |
| `provider.db-wal`, `provider.db-shm` | `0600` | WAL and shared-memory files while the database is open. |
| `master.key` | `0600` | Raw 32-byte master key, unless `FRIENDSNET_MASTER_KEY` is set. |

## Tables

The schema has ten application tables plus `schema_migrations`.

| Table | Purpose and key relationships |
| --- | --- |
| `providers` | One provider row: ID, name, control-plane certificate and encrypted key, fingerprint, admin password hash, TOTP secret, creation time, and the administration TLS certificate PEM, encrypted private key, and normalized SAN set. Referenced by networks, devices, lighthouses, sessions. |
| `networks` | Provider network: ID, owning provider, name, IPv4 and IPv6 prefixes, group catalog, revision counter, creation time. Unique per provider name. Referenced by CAs, hosts, lighthouses, invites. |
| `cas` | Network CA generations: certificate, encrypted key, fingerprint, validity, predecessor, status (`active`, `predecessor`, `retired`). Referenced by hosts. |
| `devices` | A physical device within a provider: API Ed25519 public key, name, OS, arch, agent version, last seen. Unique per provider and public key. Referenced by hosts. |
| `hosts` | One network membership: device, host name, Nebula public key, certificate and fingerprint, groups, addresses, signing CA, revocation time, validity, applied revision, health JSON, last seen, transfer endpoint in use. Unique per network name. |
| `lighthouses` | One provider network registration on a lighthouse: local registration ID, instance ID, identity key, TLS pin, tunnel address, transfer address and port, underlay and UDP port, Nebula key and certificate, addresses, groups, status, last seen. Unique per network and instance ID. |
| `transfer_endpoints` | Advertised host-facing addresses per lighthouse, with a priority. Referenced by lighthouses. |
| `invites` | Invite metadata: network, token hash, expiry, proposed name and groups, used/revoked timestamps, encrypted one-time X25519 private key, its public key, and the designated lighthouse. Also referenced by hosts via `used_by_host_id`. |
| `audit` | Append-only actor/action/target/time/details records for logins, networks, CAs, invites, enrollments, renewals, revocations, claims, and rotations. |
| `sessions` | Admin console sessions: provider, creation, expiry, revocation time. |

`schema_migrations` records the applied schema version; migrations run in
`provider.Open`, which every CLI command and `serve` use.

## Key protection

- CA private keys, the control-plane private key, and the provider admin TLS
  private key (ECDSA P-256, PKCS#8 PEM) are stored only as AES-256-GCM envelopes.
  The encryption key is `SHA-256(master)`, the associated data is
  `friendsnet-key-v1`, and the envelope starts with a format-version byte.
- The master key is never stored in the database. It comes from `master.key` or
  the `FRIENDSNET_MASTER_KEY` environment value.
- Consequently a database-only copy cannot decrypt a CA key, sign a certificate,
  unlock an invite key, use the admin TLS certificate key, or run a tunnel. The
  database and master key must be backed up and restored together.
- The admin TLS certificate PEM and normalized SAN set are non-secret row fields;
  the matching private key is encrypted with the master key. `fnd serve` reuses
  the stored certificate while it is valid and its SAN set matches the current
  configuration, and replaces it when missing, expired, or the SAN set changed.
- Invite one-time private keys are removed as soon as the invite is used,
  revoked, or expires.

## Concurrency

`serve` and standalone CLI commands can use the same directory at once.

- Each process opens its own connection pool. SQLite WAL permits one writer at a
  time and concurrent readers.
- Foreign keys are enabled, and every connection waits up to five seconds for a
  write lock before failing.
- The provider opens with a single pooled connection per process, so it does not
  queue writes internally. It does not hold long write transactions: each
  mutation commits before returning.
- A CLI mutation is visible to `serve` on its next database query. The tunnel
  reconciler also polls registrations every two seconds, so a lighthouse claimed
  or removed by the CLI is picked up without restarting `serve`. A few values are
  loaded once at startup instead of read per query: the provider identity,
  config, and prepared administration transport/certificate. After editing
  `admin_tls`, `admin_tls_hosts`, `admin_public_url`, or `admin_addr`, or after
  `fnd identity rotate`, restart `serve` so the new values, certificate, and
  tunnel identity take effect.
- If a write cannot acquire the lock within five seconds, that command fails with
  a database-locked error and can be retried. There is no cross-process
  transaction spanning a user action.

## Backup and restore

`fnd backup` checkpoints the WAL and writes `provider.db`, `master.key`, and
`config.json` into a mode-`0600` tar.gz. `fnd restore` refuses a directory that
already contains a provider, extracts the archive, opens the database, and
returns the restored provider row.

Restoring on a clean host preserves networks, CAs, host inventory, lighthouse
registrations, sessions, and the stored admin TLS certificate (so the
certificate fingerprint stays stable while it remains valid and the SAN set is
unchanged). A restore that omits `master.key` opens structurally but cannot use
any encrypted key, including the admin TLS private key.

## Migrations

Migrations are ordered, recorded in `schema_migrations`, and reversible. They
apply automatically in `provider.Open`, so the first `fnd` command after an
upgrade can migrate the database. Roll back with the previous binary only
together with the matching pre-upgrade backup.
