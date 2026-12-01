# Tasks — 000001 Network bootstrap

Ordered. Every task names the criterion it satisfies. A task with no criterion is scope creep; a criterion with no task is unmet.

## Foundation

- [ ] R-006 set up the Rust crate: binary + lib, `tokio`, `clap`, `serde`, `sea-orm` with `sqlx-sqlite`, migration crate; no network calls anywhere in this requirement
- [ ] R-001 define the on-disk state root and its layout (`ca/`, `hosts/`, `nebula/`, `state.sqlite`, `audit.log`), configurable, defaulting under the OS config dir
- [ ] R-002 write a `secure_file` helper that creates files at 0600 and a `verify_mode` check that refuses to read a key whose mode is looser
- [ ] R-016 write the `nebula-cert` wrapper: `keygen`, `ca`, `sign -in-pub`, with version assertion at startup and verbatim error surfacing
- [ ] R-007 create the first SeaORM migrations for `networks`, `hosts`, `signatures`; enable `PRAGMA foreign_keys`
- [ ] R-007 implement the audit writer: one row per signature action, plus an append-only `audit.log` mirror

## Owner's PC (`init`)

- [ ] R-001 implement `fnet init --network <name> --cidr <range>`: generate CA via `nebula-cert ca` only when absent, store `ca.crt` and `ca.key` at 0600
- [ ] R-003 print the CA fingerprint at creation and implement `fnet ca fingerprint` that recomputes it from `ca.crt` alone
- [ ] R-005 refuse to run `init` when a CA already exists, naming the existing path and fingerprint; require an explicit `--replace` that the docs discourage
- [ ] R-010 generate the PC's own keypair and sign its certificate from the existing CA, reusing the CA without touching `ca.key` when only the host cert is missing
- [ ] R-004 assign the PC the network's first overlay IP and the `owner-pc` role, and record name, IP, groups, fingerprint in `hosts`
- [ ] R-009 key each network's state by name so two networks coexist on one machine without path or database collision

## Lighthouse (`lighthouse init` / `lighthouse join`)

- [ ] R-011 implement `fnet lighthouse init`: generate the keypair if absent, print public IP, port, network name, and a `bootstrap-token` carrying the public key and expiry
- [ ] R-011 bind the printed token to the network name and refuse tokens for another network
- [ ] R-012 implement the `bootstrap` method on the lighthouse listener and the PC-side `lighthouse join`: PC signs only after the lighthouse proves possession of the key named in the token
- [ ] R-013 encrypt certificate delivery to the token's public key; abort if the key changes mid-exchange
- [ ] R-014 refuse to regenerate the lighthouse keypair when it exists; keep the existing identity and certificate and report waiting state instead
- [ ] R-015 add an assertion (and a test) that no code path writes `ca.key` outside the PC's state root; assert absence on the lighthouse before signing anything

## Wire-up and verification

- [ ] R-016 generate deterministic Nebula configs for PC and lighthouse; write headers marking them generated
- [ ] R-016 supervise `nebula -config <path>` as a child process with restart backoff, and hold startup until a certificate exists
- [ ] R-016 implement `fnet status` distinguishing `no-identity`, `configured`, `running`, and `peer-reachable`, and reconciling database rows against files on disk
- [ ] R-017 implement passphrase prompting (no echo, no argv), passed to `nebula-cert ca -encrypt` through the stdin password reader; confirm by re-entry before the CA is considered created
- [ ] R-018 implement `--no-encrypt`: plain key at 0600, two-line exposure warning, `ca-unencrypted` audit row, and a `status` line that keeps reporting it
- [ ] R-019 implement the passphrase path for signing: a wrong or missing passphrase aborts before `nebula-cert sign` runs, leaves no partial certificate, and returns a distinct authentication error
- [ ] R-020 implement range selection: read every joined network from state, draw a random `10.x.y.0/24` avoiding overlap, validate explicit `--cidr` (inside `10.0.0.0/8`, prefix `/24` or narrower, no overlap) and refuse with the conflicting network named
- [ ] R-022 store CA and host validity windows plus computed rotation dates (CA 8 months, hosts 60 days); no scheduler behaviour in this requirement, only the records
- [ ] R-008 add a test that fails if a `*.key` file with CA contents appears anywhere under version control
- [ ] R-001..R-016 write the acceptance test that walks the whole bootstrap twice — second run must refuse and change nothing
