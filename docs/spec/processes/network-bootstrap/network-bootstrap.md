# Process — network bootstrap

Standing up a network from nothing: CA on the owner's PC, the PC's own identity, then the lighthouse's identity, until both are hosts in a working overlay.

## Trigger and outcome

**Trigger:** the owner starts the service on his PC for a network that does not exist yet.

**Success:** a CA keypair exists on the PC only; the PC and the lighthouse each hold a certificate signed by that CA; both run Nebula with generated configs; the lighthouse answers discovery for the network.

## Steps

**On the owner's PC**

1. Owner starts the service for a named network.
2. Service creates the CA keypair **if absent** — `ca.key`, `ca.crt`, at 0600, on this machine only.
3. Service creates this PC's host keypair and certificate **if absent**: first overlay IP in the range, groups such as `owner`.
4. Service prints the CA fingerprint — the value every later invitation quotes.

**On the lighthouse**

5. Owner starts the service on the lighthouse.
6. Lighthouse service creates its keypair **if absent**, and prints three values: its **public** reachable IP, its port, and a bootstrap token that carries its **public key** plus an expiry.
7. Owner carries those three values to the service on his PC and enters them.

**Back on the PC**

8. Service verifies the lighthouse proves possession of the private key matching the token's public key, then signs the lighthouse certificate with the CA key — assigning the network's lighthouse IP and the `lighthouse` group.
9. Service delivers the certificate to the lighthouse over the same verified channel, and hands it its config inputs: CA certificate, its own cert and key, the peer list.
10. Lighthouse writes its config and starts Nebula.
11. Service on the PC writes its own config and starts Nebula.
12. Both hosts see each other; the network exists.

## Sequence

The diagram names each participant as `<owner> <unit type>`, which is how every process in this document set is drawn: the unit type says what runs there, the owner prefix says whose it is.

```mermaid
sequenceDiagram
    autonumber
    actor Owner
    participant PC as owner fnet
    participant LH as lighthouse fnet

    Owner->>PC: fnet init --network NAME
    activate PC
    PC->>PC: nebula-cert ca -encrypt, only if absent
    PC->>PC: keygen and sign own host certificate
    PC-->>Owner: CA fingerprint and rotation dates
    deactivate PC

    Owner->>LH: start service
    activate LH
    LH->>LH: keygen only if absent
    LH-->>Owner: static IP, port, TLS pin, bootstrap-token
    deactivate LH

    Owner->>PC: fnet lighthouse join IP PORT TOKEN
    activate PC
    PC->>LH: GET /v1/identity?network=NAME
    LH-->>PC: public key, TLS digest, nonce
    PC->>PC: compare returned key with the token
    alt public key does not match the token
        PC--xOwner: abort, nothing signed
    else key matches
        PC->>LH: POST /v1/bootstrap-proof with nonce
        LH-->>PC: signature over nonce
        PC->>PC: verify signature with token key
        alt signature invalid
            PC--xOwner: abort, endpoint is not the intended lighthouse
        else signature valid
            PC->>PC: nebula-cert sign -in-pub, reading ca.key from disk
            PC->>LH: POST /v1/bootstrap-certificate sealed to lighthouse key
            LH->>LH: unseal, write certificate, render config
            LH-->>PC: 200 installed
            PC->>PC: render config and start nebula
            LH->>LH: start nebula
            PC->>LH: ping over the overlay
            LH-->>PC: ICMP reply
        end
    end
    deactivate PC
```

## API methods used

All four are calls from `owner fnet` to `lighthouse fnet` on the public listener. Fields and error codes: [api.md](../../units/0001%20friends-network/service/api.md).

| Step | Method | Link |
|---|---|---|
| 6 | `GET /v1/health` | [health](../../units/0001%20friends-network/service/api.md#get-v1health) |
| 8 | `GET /v1/identity` | [identity](../../units/0001%20friends-network/service/api.md#get-v1identitynetworkname) |
| 8 | `POST /v1/bootstrap-proof` | [bootstrap-proof](../../units/0001%20friends-network/service/api.md#post-v1bootstrap-proof) |
| 9 | `POST /v1/bootstrap-certificate` | [bootstrap-certificate](../../units/0001%20friends-network/service/api.md#post-v1bootstrap-certificate) |

## Requirements

| Property | Target | Consequence if missed |
|---|---|---|
| CA key location | owner's PC only; never on the lighthouse, never in transit | The one file that can impersonate every host, on an internet-facing box |
| CA creation idempotency | creates only if absent; refuses to overwrite without an explicit flag | A second run silently replaces the trust root and strands every enrolled device |
| Bootstrap token lifetime | **15 minutes** (decided 2026-12-02) — one walk from console to machine | A leaked token lets an attacker take the lighthouse's identity |
| Token contents | lighthouse public key + expiry + network name; no private key | — |
| Proof of possession | PC signs only after the lighthouse proves control of the private key | A machine that merely knows the endpoint can steal the lighthouse's identity |
| Endpoint reachability | lighthouse's public IP and port discoverable without the overlay | Chicken-and-egg: the first certificate needs a channel, the overlay needs the certificate |
| Address stability | lighthouse holds a static global IP and a single public listener | A moving address breaks every peer's config and every invitation already issued |
| Certificate delivery | encrypted to the lighthouse's token key; rejected if the key changes mid-flight | A relay or stranger on the path substitutes a certificate |
| Lighthouse restart safety | re-running with an existing identity refuses to regenerate keys | Regenerating the key invalidates the certificate every peer already trusts |
| Offline independence | bootstrap needs no third party — only the two machines and the owner | A dependency that must exist before trust exists |

## Failure modes

- **Lighthouse token expired between steps 6 and 7** — owner restarts the lighthouse service to issue a fresh one; no certificates created yet, nothing to unwind.
- **PC unreachable at step 9** — lighthouse keeps its keypair, prints "awaiting certificate", retries; a half-bootstrapped lighthouse must never start Nebula with no identity and then appear healthy.
- **Wrong IP entered at step 7** — connection fails before any signature; no certificate is issued, because signing follows proof of possession, not the address.
- **CA exists but PC certificate does not** — regenerated from the existing CA; the CA is never touched.
- **Both hosts bootstrapped, then the PC dies** — the network keeps running (peers already trust each other) but no new host can enrol and no certificate can be rotated. This is the disaster case; `TBD(owner)` what the recovery path is.

## Open decisions

- **Decided 2026-12-02:** bootstrap token lifetime is 15 minutes.
- **Decided 2026-12-01:** one public listener on the lighthouse, with distinct methods per purpose — no second port. It stays open, because friend enrollment is unauthenticated inbound by definition.
- **Decided 2026-12-01:** the lighthouse has a static global IP, as Nebula requires of a lighthouse; the bootstrap flow may rely on that address being stable.
- **Decided 2026-12-01:** the two token types get distinct names — `bootstrap-token` (lighthouse identity, short-lived) and `invite` (a friend's permission to enrol).
- **Decided 2026-12-01:** the PC dials the lighthouse directly at its public endpoint. The lighthouse never dials back, because it cannot reach a machine that is not yet on the overlay.
- **Decided 2026-12-01:** the owner hand-carries the three values. That manual step is the trust anchor for the first certificate and is never automated.
