# Tasks — 000002 Device enrollment

Ordered. Every task names the criterion it satisfies.

## Invite side (owner's PC)

- [ ] R-001 add `invites` reads/writes to the SeaORM layer: create, look up by token hash, mark used, list, revoke
- [ ] R-001 implement `fnet invite --to <label> --group <g> [--ip] [--name]`: reserve an overlay IP, generate a 256-bit token, store only its hash, set `expires_at = now + 15m`
- [ ] R-016 implement the blob encoder: versioned, self-contained, base64url; print it with the expiry on one line so both are copied together
- [ ] R-017 implement the blob decoder with per-field validation and a distinct error per defect (missing field, bad encoding, unsupported version)

## Device side (friend)

- [ ] R-004 generate the keypair locally via `nebula-cert keygen`; confirm no private key is ever serialised into a request payload
- [ ] R-016 implement `fnet join <blob>`: parse, connect to the lighthouse, send `{token, public_key, device_name}`, print progress states (`connecting`, `waiting for owner`, `enrolled`)
- [ ] R-005 verify the returned chain against the blob's CA fingerprint with `nebula-cert verify`; on mismatch, abort and print the expected and received fingerprints
- [ ] R-011 write the Nebula config only after verification: CA bundle, host cert, key, lighthouse address, firewall default (ICMP only)
- [ ] R-007 keep the tunnel start out of the critical path until the config is verified and written

## Lighthouse

- [ ] R-013 implement the `enroll` TLS method with the pinned SPKI fingerprint; reject clients that cannot complete the handshake
- [ ] R-013 implement the `relay` call to the owner's host over the overlay with a bounded timeout, and surface the owner's error text verbatim
- [ ] R-013 assert at startup that no CA key material exists on the lighthouse, and refuse to serve if a `ca.key` is found

## Signing (owner's PC)

- [ ] R-002 enforce expiry inside the same transaction that marks the invite used; an expired invite never reaches the signer
- [ ] R-003 enforce single use: `UPDATE invites SET used_at … WHERE used_at IS NULL` must affect exactly one row, otherwise abort
- [ ] R-012 take groups and overlay IP from the invite row, ignore any values supplied by the device, and record divergence when they differ
- [ ] R-009 reject an overlay IP already present in `hosts` or reserved by a live invite, before invoking `nebula-cert sign`
- [ ] R-010 write one `signatures` row per successful sign with invite id, device name, groups, IP and fingerprint
- [ ] R-006 return the owner-offline failure within 30 seconds and leave no partial state on the lighthouse

## Verification

- [ ] R-007 acceptance test: invite → join → ping succeeds inside 120 seconds on a clean machine
- [ ] R-002..R-003 negative tests: expired invite, replayed invite, wrong-version blob, tampered CA fingerprint
- [ ] R-008 idempotent re-run: same token twice returns the same certificate and creates no second host
- [ ] R-011 run the whole flow on a NATed machine with no port forwarding
