# Plan — 000001 Network bootstrap

Depends on criteria: R-001 … R-016

## Affected system parts

- `spec/units/0001 friends-network/service/` — new binary, CLI surface, subprocess supervision
- `spec/units/0001 friends-network/database/` — first migrations: `networks`, `hosts`, `signatures`
- `spec/processes/network-bootstrap/` — becomes the executable flow this plan implements
- `spec/processes/enrollment/` — not implemented here, but the signing path is shared, so it is designed once

## Approach

Single Rust binary, one crate with a `lib` for testability, three modes selected by subcommand: `init` (owner's PC), `lighthouse` (VPS), `status`.

**Certificate work is subprocess work.** Every certificate artefact comes from `nebula-cert`, invoked with explicit flags, never reimplemented:

- `nebula-cert keygen -out-key <path> -out-pub <path>` — keypair generated **where it will live**.
- `nebula-cert ca -name <network> -encrypt -argon-memory … -argon-iterations … -out-crt ca.crt -out-key ca.key` — only when absent. `-encrypt` makes `nebula-cert` prompt and write the key in Argon2-encrypted form; the passphrase is prompted by our CLI and never passed as an argument (arguments are visible in `ps`).
- `nebula-cert sign -ca-crt ca.crt -ca-key ca.key -in-pub <pub> -name <host> -networks <ip/prefix> -groups <g> -out-crt <path>` — signing a key we were handed, never generating one on the signer. `-in-pub` is what makes the custody rule in the constitution mechanically true rather than aspirational.

Stderr and exit codes are captured and surfaced verbatim; a `nebula-cert` failure is never swallowed into a generic error.

**Identity state is authoritative on disk, mirrored in SQLite.** The CA key, host keys and certificates are files with 0600 permissions under a configured root. SQLite holds the index — names, IPs, fingerprints, audit — and can be rebuilt from the files if it is lost. The reverse is not true, which is the right direction for a trust root.

**Bootstrap exchange** is a single TLS-style handshake on the lighthouse's one listener, method `bootstrap`: the lighthouse sends its public key and network name, the PC verifies the public key matches the `bootstrap-token` the owner pasted, signs it with `-in-pub`, and returns the certificate. The token is a carrier for the public key and a short expiry, not a credential the lighthouse could use on its own.

**Range selection is a collision check, not a preference.** `init` reads every network this machine already participates in, then either accepts an explicit `--cidr` or draws a random `10.x.y.0/24` that overlaps none of them. The check reads local state only; there is no registry to query and none is planned. Narrower prefixes are allowed, wider than `/24` is refused — a `/16` per person makes every future merge impossible.

**Durations are recorded, not enforced.** CA 1 year with an 8-month rotation date, hosts 90 days with a 60-day date. This requirement stores those dates; acting on them is the rotation requirement.

**Nebula runs as a supervised child process.** The service writes the config, starts `nebula -config <path>`, restarts it on unexpected exit with backoff, and reports state through `status`. It does not embed Nebula and does not parse its logs beyond exit status and a liveness probe.

**Config generation is deterministic.** Given the same database and files, generated configs are byte-identical, so a diff shows real change. Generated files carry a header saying they are generated and will be overwritten.

## Data and API changes

- New migrations: `networks`, `hosts`, `signatures` (see `database/database.md`), no destructive changes.
- New CLI surface: `fnet init`, `fnet lighthouse init`, `fnet lighthouse join <endpoint> <bootstrap-token>`, `fnet status`, `fnet config path`.
- New on-disk layout, one root: `ca/`, `hosts/<name>/`, `nebula/<name>.yaml`, `state.sqlite`, `audit.log`.
- No network API beyond the lighthouse listener defined in `service.md`.

## Risks

- **`nebula-cert` flag drift across versions** — pin the version, assert it at startup with `nebula-cert -version`, and fail loudly rather than degrade. Mitigation is a version check, not hope.
- **A half-bootstrapped lighthouse looks healthy** — it has a config and a running process but no certificate, so it answers nothing. Mitigation: `status` must distinguish `no-identity` from `running`, and Nebula must not be started without a certificate.
- **A forgotten CA passphrase is a lost trust root.** Encryption converts "stolen key" into "forgotten key", and there is no recovery. Mitigation: at creation, print an explicit recovery instruction — store the passphrase in a password manager *and* keep an offline copy of `ca.key` — and require the owner to re-enter the passphrase once to confirm before the CA is used.
- **The opt-out becomes the default in practice.** A `--no-encrypt` flag exists because the owner asked for it; the risk is that convenience wins later. Mitigation: the flag prints a two-line warning naming what a stolen disk would mean, and writes a `ca-unencrypted` audit row that `status` keeps showing.
- **File permissions still matter after encryption.** The encrypted key is offline-guessable at leisure; mode 0600 plus the Argon2 cost is the only thing between an attacker and an offline crack. Both checks stay.
- **Owner runs `init` twice on a machine that already has a network** — refused by `R-005`; the risk is the operator working around the refusal. Mitigation: the error names the existing CA path and fingerprint so the mistake is visible.
- **SQLite and files diverge** (row says enrolled, no certificate on disk) — `status` reconciles and reports drift instead of assuming either side is right.

## Rollout and rollback

Owner's machine only; no distribution. Rollback is deleting the state root, which is safe *before* any friend is enrolled and forbidden afterwards — the plan therefore treats first successful enrollment as the point of no return and says so in `status` output.

## Open decisions

- `TBD(owner)` Whether `status` also probes reachability of the lighthouse, or only reads local state.
