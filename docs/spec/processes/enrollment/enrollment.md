# Process — enrollment

Getting one new device onto one person's network, where the CA key stays on that person's machine.

## Trigger and outcome

**Trigger:** the network owner issues an **invite** — lighthouse address, lighthouse port, an invite token, and the CA fingerprint — and hands it to a specific person out of band.

**Success:** the friend's device holds a host certificate signed by the owner's CA, a config trusting that network's CA and pointing at that lighthouse, and a working tunnel. The owner has an audit record naming the device, the groups, the overlay IP, and the invite that authorised it.

## Steps

1. **Owner issues an invite.** Picks the invitee, the groups the device may hold, optionally a device name and overlay IP. Generates an invite token bound to those choices. Output is a single shareable artifact: lighthouse IP, lighthouse port, invite token, **and the CA certificate fingerprint** — without which the device cannot tell the real CA from one presented by a compromised relay.
2. **Friend starts enrollment on the new device.** Pastes the artifact. The device generates its keypair locally — the private key never leaves the device, not even to the owner.
3. **Device submits its public key** to the lighthouse's single public listener, using the enrollment method, authenticated by the invite token. No certificate exists yet, so this request is unauthenticated by design and gated only by the token.
4. **Lighthouse relays the request** to the owner's service **over the Nebula overlay**: the owner's host is itself a member host of that network, so the lighthouse reaches it without any inbound port on the owner's router or PC. If the owner's host is not on the overlay, the relay fails immediately — nothing is queued (decided 2026-12-01, see failure modes).
5. **Owner's service signs.** Validates the token again, assigns overlay IP and groups from the invitation, signs the host certificate with the CA key, keeps an audit record. If the owner's host is not on the overlay, this step cannot happen and the request fails immediately — nothing is queued.
6. **Certificate returns** to the device through the same relay path.
7. **Device writes its config** (CA trust bundle, host cert, key, lighthouse list) and brings the tunnel up.
8. **Owner sees the device appear** as active in the network's inventory.

## Sequence

Enrollment, including the three ways it must fail loudly: owner offline, invite dead, and a lighthouse that is not the one the invite named.

```mermaid
sequenceDiagram
    autonumber
    actor Owner
    participant OCLI as owner fnet cli
    participant OSVC as owner fnet service
    actor Friend
    participant FCLI as friend fnet cli
    participant FSVC as friend fnet service
    participant LH as lighthouse fnet

    Owner->>OCLI: fnet invite --to NAME --group friend
    activate OCLI
    OCLI->>OSVC: invite.create
    activate OSVC
    OSVC->>OSVC: reserve overlay IP, mint token, store hash, set 15 minute expiry
    OSVC-->>OCLI: invite blob
    deactivate OSVC
    OCLI-->>Owner: blob
    deactivate OCLI

    Owner->>Friend: send the blob in chat
    Friend->>FCLI: fnet join BLOB
    activate FCLI
    FCLI->>FSVC: join.run
    activate FSVC
    FSVC->>FSVC: nebula-cert keygen, private key stays on the device
    FSVC->>LH: POST /v1/enroll with pinned TLS
    activate LH
    LH->>OSVC: POST /v1/relay/sign over the overlay
    activate OSVC
    alt owner service is offline
        OSVC--xLH: 503 owner_offline
        LH--xFSVC: 503 owner_offline
        FSVC--xFCLI: error owner_offline
        FCLI--xFriend: ask for a new invite
    else invite expired or already used
        OSVC--xLH: 410 invite_expired or invite_used
        LH--xFSVC: 410 with the code
        FSVC--xFCLI: error invite dead
        FCLI--xFriend: ask for a new invite
    else invite valid
        OSVC->>OSVC: sign with ca.key, mark invite used, write audit row
        OSVC-->>LH: 200 certificate, CA, overlay IP, groups
        LH-->>FSVC: 200 same payload
        FSVC->>FSVC: verify chain against the invite CA fingerprint
        alt fingerprint mismatch
            FSVC--xFCLI: abort, no config written
            FCLI--xFriend: certificate did not verify
        else fingerprint matches
            FSVC->>FSVC: write config and start nebula
            FSVC->>OSVC: ping over the overlay
            OSVC-->>FSVC: ICMP reply
            FSVC-->>FCLI: enrolled
            FCLI-->>Friend: connected
        end
    end
    deactivate LH
    deactivate OSVC
    deactivate FSVC
    deactivate FCLI
```

## API methods used

Two methods, different directions: `friend fnet service` → `lighthouse fnet` over the internet, then `lighthouse fnet` → `owner fnet service` over the overlay. Fields and error codes: [api.md](../../units/0001%20friends-network/service/api.md).

On each machine the human step goes through IPC first: `invite.create` on the owner's side and `join.run` on the friend's ([ipc.md](../../units/0001%20friends-network/service/ipc.md)).

| Step | Method | Link |
|---|---|---|
| 3 | `POST /v1/enroll` | [enroll](../../units/0001%20friends-network/service/api.md#post-v1enroll) |
| 4 | `POST /v1/relay/sign` | [relay/sign](../../units/0001%20friends-network/service/api.md#post-v1relaysign) |

## Requirements

| Property | Target | Consequence if missed |
|---|---|---|
| End-to-end enrollment time | `TBD(owner)` | A friend abandons the attempt and asks for help manually |
| Invite token lifetime | **15 minutes** from issue (decided 2026-12-01) | A leaked chat message becomes permanent access |
| Invite binding | must bind invitee, network, groups; unusable in another network | One network's invite enrolls a device into another |
| Private key transit | zero — public key only | Compromise of the relay exposes every enrolled host |
| Replay resistance | a used invite cannot mint a second certificate | One invite, many devices |
| Signer availability | **fail fast** (decided 2026-12-01): explicit "owner offline" error, nothing queued | Silent loss: friend waits forever with no error |
| Relay path | over the Nebula overlay only; no inbound port on the owner's PC or router | Every owner needs a public IP and a hole in their firewall |
| Enrollment endpoint exposure | the lighthouse's public enrollment port is rate-limited, token-gated, and holds no key material | The one internet-facing component becomes the way in |
| Chain verification | device rejects any certificate whose CA does not match the fingerprint from the invitation | A compromised relay enrols the device into an attacker's network |
| Auditability | one record per signature: device, groups, IP, token id, timestamp | No way to answer "who let this device in" |

## Failure modes

- **Invite expired or already used** — device must say so plainly, not hang. Owner reissues.
- **Owner's machine offline** — request fails with an explicit "owner unreachable, ask for a new invite". Nothing is queued anywhere. Must never silently drop.
- **Invite valid but device already enrolled** — idempotent: return the existing certificate if still valid, otherwise treat as rotation.
- **Overlay IP collision** — reject at signing, not at connect time, or two devices fight over one address.
- **Overlay down** — the owner's host is off the overlay, so the relay cannot deliver. **Decided 2026-12-01: fail fast.** The device gets an explicit "owner offline, request a new invitation" and the lighthouse queues nothing.
- **Certificate signed but never delivered** — the device retries with the same token; the owner's inventory must not end up with a phantom host. `TBD(owner)` reconciliation rule.

## Open decisions

- `TBD(owner)` Invite token encoding and signing — one entry, held in `docs/constitution.md`, not restated here.
- **Decided 2026-12-01:** the lighthouse relays and nothing more. It holds no invite table, validates no token, and cannot mint a certificate; it never sees `ca.key`.
- **Decided 2026-12-01:** one copyable blob is the delivery channel; QR and link forms are future work.
