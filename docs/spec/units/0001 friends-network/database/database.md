# friends-network — database

## Engine and hosting

SQLite, embedded in the service process — no server, no port, no credentials. One file per machine at a path the owner controls (default under the OS config directory). Accessed through **SeaORM** with `sqlx-sqlite`; raw SQL strings are a review defect, migrations only.

Rationale: the state is small (networks, hosts, invites, audit), single-writer, and must survive a reboot without an operator. SQLite gives transactional writes and queryable audit for free; a client-server database would add an account, a listener and a backup problem for a tool that runs on one person's PC.

## Schema

### `networks`

| Column | Type | Notes |
|---|---|---|
| `id` | integer PK | |
| `name` | text, unique | Network name; also the CA subject name |
| `cidr` | text | Overlay range, e.g. `10.42.0.0/24` |
| `ca_cert_path` | text | Path to `ca.crt` — a reference, never the key |
| `ca_fingerprint` | text | SHA-256, the value quoted in invites |
| `created_at` | timestamp | |

### `hosts`

| Column | Type | Notes |
|---|---|---|
| `id` | integer PK | |
| `network_id` | FK → `networks.id`, cascade | |
| `name` | text | Unique per network |
| `overlay_ip` | text | Unique per network |
| `groups` | text | Comma-separated, as signed |
| `role` | text | `owner-pc`, `lighthouse`, `friend` |
| `cert_path` | text | Where the certificate lives |
| `public_key` | text | Base64; **never** a private key |
| `enrolled_at` | timestamp | |
| `status` | text | `active`, `revoked`, `pending` |

Unique constraints: `(network_id, name)`, `(network_id, overlay_ip)`. Both are enforced by the database, not only by application checks — an IP collision that reaches connect time is a bug that looks like a Nebula problem.

### `invites`

| Column | Type | Notes |
|---|---|---|
| `id` | integer PK | |
| `network_id` | FK → `networks.id` | |
| `token_hash` | text, unique | Hash only; the token itself is never stored |
| `invitee` | text | Free-form label of who it is for |
| `groups` | text | Groups the invite grants |
| `overlay_ip` | text | Address reserved for this invite: owner-specified, or a random free address from the network's pool (decided 2026-12-02). Reserved at invite time so two live invites cannot claim one address. |
| `created_at` / `expires_at` | timestamp | 15-minute lifetime |
| `used_at` | timestamp, nullable | Set once, at first successful signature |
| `used_by_host_id` | FK → `hosts.id`, nullable | |

### `signatures`

Append-only audit. One row per certificate the CA produced.

| Column | Type | Notes |
|---|---|---|
| `id` | integer PK | |
| `network_id` | FK | |
| `host_id` | FK, nullable | Null for the CA's own creation |
| `action` | text | `ca-create`, `host-sign`, `lighthouse-sign`, `rotate`, `revoke` |
| `fingerprint` | text | Certificate fingerprint |
| `detail` | text | Groups, IP, invite id — no key material |
| `created_at` | timestamp | |

No update or delete path is defined for this table; a correction is a new row.

## Invariants

- **No secrets in the database.** Columns hold paths, fingerprints, public keys and token *hashes*. A `*.key` column appearing in any migration is a defect; the CA key and host private keys live on disk, owned by the process user, mode 0600.
- **Tokens are stored hashed**, compared in constant time; the plaintext exists only in the invite string handed to the friend.
- **The database never decides authorization.** Groups come from what the CA signed; a row is a record of what happened, not a grant.
- **Foreign keys are enforced** (`PRAGMA foreign_keys = ON` at connection open) — SeaORM does not turn this on for you.

## Migrations

SeaORM migrations, versioned in the repository, applied automatically at service start and refused if the schema is newer than the binary. Forward-only: a failed migration stops the service rather than leaving a half-migrated file. Before applying any migration on an existing database, the service copies it aside as `*.bak-<timestamp>`.

## Retention and growth

Small by design: a handful of networks, tens of hosts, hundreds of signatures per year. No archival policy needed for years. `signatures` is the only table that grows without a delete path, and it should — that is the point. The database stays a single file, so backup is copying it while the service is stopped.
