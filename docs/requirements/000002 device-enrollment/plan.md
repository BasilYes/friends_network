# Plan — 000002 Device enrollment

Depends on criteria: R-001 … R-017

## Affected system parts

- `spec/units/0001 friends-network/service/` — new commands `invite` and `join`, the lighthouse `enroll` method
- `spec/units/0001 friends-network/database/` — `invites` table becomes live; `hosts` gains rows from signing
- `spec/processes/enrollment/` — this is the executable form of that process
- `spec/processes/network-bootstrap/` — the bootstrap exchange now also carries the lighthouse's TLS pin

## Approach

**The invite is a blob of facts, not a permission signed by anything.** It carries: version, network name, lighthouse address and port, the lighthouse's TLS fingerprint, the CA certificate fingerprint, and a 256-bit random token. Only the last item is secret, and only its SHA-256 is stored in `invites`. Nothing in the blob is signed, because nothing in it grants access — the grant lives in the owner's database, keyed by that token hash.

**Transport is TLS pinned to the blob.** The device connects to the lighthouse listener and verifies the server's SPKI fingerprint against the value in the blob. Without that pin, the token travels in cleartext and anyone on the path can enrol first and win the race. The pin is established at bootstrap — the lighthouse already hands the PC its public key there, so it hands over its TLS fingerprint in the same exchange — and it changes only when the lighthouse is re-bootstrapped. `TBD(owner)` whether to use a self-signed certificate generated at first start or a static keypair shipped with the config; the pin makes either safe.

**The lighthouse is a relay that cannot read the grant.** It receives `{token, public_key, device_name}` over TLS, forwards the same payload to the owner's host over the overlay, and returns whatever the owner's service says. It never validates the token itself and holds no table of invites — if it did, it would need a copy of the database and would become a second authority.

**Signing happens once, against the invite row.** The owner's service looks up the token hash inside a transaction, checks expiry and unused state, assigns groups and overlay IP **from the database row** — never from the request — calls `nebula-cert sign -in-pub` with those values, marks the invite used in the same transaction, and writes one `signatures` row. `R-003` and `R-012` are the same rule from two sides: the request cannot widen what the invite allows.

**The device verifies before trusting.** After receiving the certificate and CA, it checks the chain against the fingerprint from the blob using `nebula-cert verify`, refuses to write any config on mismatch, and only then generates the Nebula config and starts the tunnel.

**Failures are immediate and named.** Owner offline, invite expired, invite used, fingerprint mismatch, IP collision: each is a distinct error the CLI prints verbatim, with the fix in the message ("ask for a new invite", "the lighthouse identity changed, verify with the owner").

## Data and API changes

- `invites`: populated by `fnet invite`; `token_hash` unique; `used_at` set inside the signing transaction.
- `hosts`: one row per successful enrollment, plus `public_key`.
- Listener methods: `enroll` (device → lighthouse, TLS), `relay` (lighthouse → owner, overlay).
- CLI: `fnet invite --to <label> --group <g> [--ip <addr>] [--name <device>]`, `fnet join <blob>`, `fnet invites list`, `fnet invites revoke <id>` (revoke marks unused invites dead; it is not certificate revocation).

## Risks

- **The 15-minute window is a UX trap.** Owner generates an invite, sends it, then gets distracted; the friend runs it 20 minutes later. Mitigation: `fnet invite` prints the expiry in the same line as the blob, the blob carries `expires_at` so the device fails locally and instantly, and the error tells the friend to ask for a fresh one — never a network timeout that looks like a firewall problem.
- **Race on a leaked token.** Whoever reaches the lighthouse first with the token gets the certificate. Mitigation: 15-minute life, single use, and the invite names the intended device so a mismatch is visible in the audit row.
- **Pinned fingerprint rotation.** Re-bootstrapping a lighthouse changes its TLS fingerprint and invalidates every outstanding invite. Mitigation: document it, and print the new pin at bootstrap so the owner knows to reissue.
- **The relay trusts the owner's host to be honest**, and the owner's host trusts the relay to deliver faithfully. Mitigation: the device independently verifies the certificate chain, so a lying relay can only cause failure, not substitution.
- **IP collision across invites** issued before either is redeemed — two invites reserving overlapping addresses. Mitigation: address reservation at invite creation, uniqueness enforced by the `hosts` unique index plus a check against unused invites.

## Rollout and rollback

Owner-only feature until a friend uses it; the first real enrollment is the moment the network stops being disposable. Rollback for a bad invite is `invites revoke`, which touches no certificates. Rollback for a bad enrollment is deleting the host row and the device's config — the certificate stays valid until it expires, which is why revocation is a separate requirement and should come before the group grows.

## Open decisions

- `TBD(owner)` TLS material for the lighthouse listener: self-signed generated at first start, or a static keypair in config.
- `TBD(owner)` Token format details: random 256-bit hex, or base32 for copy-paste friendliness.
- `TBD(owner)` Whether the friend may choose the device name, or the owner fixes it in the invite.
