# friends-network — API

The control service exposes exactly one public listener on the lighthouse. This file is the contract: every method, its credential, its body fields, and its failure codes. When an implementation and this document disagree, the implementation is wrong until this file is amended in the same change.

## Transport

- HTTPS, default port `4243`, path prefix `/v1`, JSON bodies, UTF-8.
- The client verifies the server's TLS SubjectPublicKeyInfo digest (lowercase hex SHA-256).
- During bootstrap that digest is not known yet; identity is proven by a signature over a nonce instead, and the digest is learned in the same exchange.
- After bootstrap the digest is carried in every invite, so every later connection is pinned.
- No endpoint authenticates a caller with a client certificate. A friend's device has no certificate yet — that is the whole point of enrollment.

## Credentials

| Method | Caller | What authorises it |
|---|---|---|
| `GET /v1/health` | anyone | nothing; rate-limited, discloses no membership |
| `GET /v1/identity` | owner fnet | nothing; returns a single-use nonce |
| `POST /v1/bootstrap-proof` | owner fnet | the nonce from `identity` |
| `POST /v1/bootstrap-certificate` | owner fnet | payload sealed to the lighthouse key from the bootstrap token |
| `POST /v1/enroll` | friend fnet | invite token: 15 minutes, single use, bound to one network |
| `POST /v1/relay/sign` | lighthouse fnet | overlay source must be the network's lighthouse certificate |

## Common headers

| Header | Sent on | Meaning |
|---|---|---|
| `X-Client-Version` | `POST /v1/enroll`, `POST /v1/relay/sign` | Required, format `1.<n>`. Checked before any relay, so a stale client fails in milliseconds instead of after a round trip through the overlay. |
| `Retry-After` | every `429` | Seconds to wait before retrying. |

## GET /v1/health

**Used by:** [network-bootstrap](../../../processes/network-bootstrap/network-bootstrap.md) — called once after the lighthouse starts, to tell `degraded` (no identity yet) apart from `ok`.

Liveness and version. Must not reveal network membership, certificate details, or whether an owner host is online.

**Query parameters**

| Field | Type | Required | Description |
|---|---|---|---|
| — | — | — | None. |

**Response body**

| Field | Type | Required | Description |
|---|---|---|---|
| `status` | `ok` \| `degraded` | yes | `degraded` means the process is up but cannot serve enrollment — no certificate installed, or no overlay interface. |
| `version` | string | yes | Service build version. |
| `protocol` | string | yes | API version served, e.g. `1.0`. |
| `uptimeSeconds` | integer ≥ 0 | no | Process uptime. |

## GET /v1/identity?network=NAME

**Used by:** [network-bootstrap](../../../processes/network-bootstrap/network-bootstrap.md) — step 8, first half of the identity proof.

First step of bootstrap. Returns the lighthouse public key, its TLS digest, its static address, and a single-use nonce.

**Query parameters**

| Field | Type | Required | Description |
|---|---|---|---|
| `network` | string, 1-64 chars | yes | The network the caller believes it is bootstrapping. A mismatch returns `404 network_mismatch`. |

**Response body**

| Field | Type | Required | Description |
|---|---|---|---|
| `networkName` | string | yes | Network this lighthouse serves, echoing the request. |
| `publicKey` | string, base64 | yes | Ed25519 public key. **Must** equal the key inside the bootstrap token; a mismatch aborts bootstrap with nothing signed. |
| `tlsSpkiSha256` | string, 64 hex chars | yes | TLS SubjectPublicKeyInfo digest. Pinned by every invite issued afterwards. |
| `staticIp` | string, IPv4 | yes | Static global address of the lighthouse. |
| `port` | integer 1-65535 | yes | Listener port. |
| `nonce` | string, 32-128 chars | yes | Single-use challenge for `/v1/bootstrap-proof`. |
| `nonceExpiresAt` | string, RFC 3339 timestamp | yes | When the nonce stops being accepted. |

**Errors:** `404 network_mismatch`, `409 identity_exists`, `429 rate_limited`.

## POST /v1/bootstrap-proof

**Used by:** [network-bootstrap](../../../processes/network-bootstrap/network-bootstrap.md) — step 8, second half of the identity proof.

Second step: the lighthouse signs the nonce, proving it holds the private key for the public key in the bootstrap token.

**Request body**

| Field | Type | Required | Description |
|---|---|---|---|
| `nonce` | string, 32-128 chars | yes | The nonce returned by `GET /v1/identity`, unmodified. |

**Response body**

| Field | Type | Required | Description |
|---|---|---|---|
| `signature` | string, base64 | yes | Ed25519 signature over the nonce bytes. |
| `publicKey` | string, base64 | yes | Key that produced the signature; must match the token key. |

The caller verifies the signature itself. Invalid means the endpoint is not the intended lighthouse: abort and issue nothing.

**Errors:** `400 invalid_request`, `410` nonce expired or already used, `429 rate_limited`.

## POST /v1/bootstrap-certificate

**Used by:** [network-bootstrap](../../../processes/network-bootstrap/network-bootstrap.md) — step 9, after the identity proof succeeds.

Third step: deliver the lighthouse certificate, sealed so only the holder of the token's private key can open it.

**Request body**

| Field | Type | Required | Description |
|---|---|---|---|
| `sealedCertificate` | string, base64 sealed box | yes | Opaque blob addressed to the lighthouse public key. Contents below. |

**Sealed payload contents** (inside `sealedCertificate`, never visible to the transport)

| Field | Type | Required | Description |
|---|---|---|---|
| `certificatePem` | string | yes | Lighthouse host certificate signed by the network CA. |
| `caPem` | string | yes | CA certificate the lighthouse must trust. |
| `networkName` | string | yes | Must match the lighthouse's own network name. |
| `hostName` | string | yes | Host name inside the certificate, e.g. `lighthouse-1`. |
| `overlayIp` | string | yes | Overlay address assigned at signing. |
| `groups` | array of string | yes | Security groups, at minimum `lighthouse`. |
| `caFingerprint` | string, 64 hex chars | yes | Digest of `caPem`, so the receiver can verify what it installed. |

**Response body**

| Field | Type | Required | Description |
|---|---|---|---|
| `status` | `installed` | yes | Only success value. Anything else is an error response. |
| `certificateSha256` | string, 64 hex chars | yes | Digest of the installed certificate, for the owner to compare. |
| `networkName` | string | yes | Network the identity was installed for. |
| `overlayIp` | string | yes | Address the lighthouse now holds. |

**Errors:** `400 invalid_request`, `409 identity_exists`, `422 sealed_payload_invalid`.

## POST /v1/enroll

**Used by:** [enrollment](../../../processes/enrollment/enrollment.md) — step 3, the only request a friend's device makes.

Redeem an invite. Synchronous: the certificate, an error, or `503 owner_offline`. There is no queue, no polling endpoint, and no way to submit a request for later.

**Request body**

| Field | Type | Required | Description |
|---|---|---|---|
| `inviteToken` | string, 32-256 chars | yes | Opaque, 15-minute, single-use token from the invite blob. Never logged server-side. |
| `publicKey` | string, base64 | yes | Ed25519 public key generated on the device. A private key is never sent, by any path. |
| `hostName` | string, `^[a-z0-9][a-z0-9-]{1,62}$` | yes | Proposed device name. When the invite named a device, the invite wins and the difference is recorded. |

Unknown fields are rejected (`400 invalid_request`) rather than ignored, so a client typo fails loudly.

**Response body**

| Field | Type | Required | Description |
|---|---|---|---|
| `certificatePem` | string | yes | Host certificate signed by the network CA. |
| `caPem` | string | yes | CA certificate to trust for this network. |
| `caSha256` | string, 64 hex chars | yes | Must equal the fingerprint from the invite, or the device discards the whole response. |
| `hostName` | string | yes | Name actually signed — may differ from the requested one. |
| `overlayIp` | string | yes | Assigned overlay address. |
| `groups` | array of string | yes | Groups signed into the certificate. |
| `networkName` | string | yes | Network joined. |
| `expiresAt` | string, RFC 3339 timestamp | yes | Certificate expiry. Rotation date is 60 days before it. |
| `requestId` | string | yes | Log correlation only; cannot retrieve anything later. |

**Errors:** `400 invalid_request`, `401 invalid_token`, `409` already enrolled or `ip_conflict`, `410 invite_expired` / `invite_used`, `426 unsupported_version`, `503 owner_offline`, `429 rate_limited`.

## POST /v1/relay/sign

**Used by:** [enrollment](../../../processes/enrollment/enrollment.md) — between steps 3 and 5, the lighthouse's relay to the signing host. Reached over the overlay, never from the internet.

Lighthouse fnet → owner fnet, over the overlay only. Same request and response bodies as `POST /v1/enroll`, minus the transport.

The signing host rejects any source that is not the network's lighthouse certificate (`403`), and applies expiry, single-use and address rules inside one transaction, writing one audit row per signature.

**Errors:** `401 invalid_token`, `403 forbidden`, `409` conflict, `410` dead invite.

## Error body

Every non-2xx response uses the same body.

| Field | Type | Required | Description |
|---|---|---|---|
| `code` | enum, see below | yes | Stable machine code. Clients branch on this, never on `message`. |
| `message` | string | yes | One sentence a friend can act on. Never contains a token, key material, or internal path. |
| `retryAfterSeconds` | integer ≥ 0 | no | Present on `503 owner_offline` and `429`. |
| `requestId` | string | no | Correlation id for support. |

### Codes

| Code | HTTP | Meaning | What the client should do |
|---|---|---|---|
| `invalid_request` | 400 | Body malformed or fails validation | Fix the call; do not retry unchanged |
| `invalid_token` | 401 | Token unknown or not valid in this network | Ask for a new invite |
| `invite_expired` | 410 | Past its 15 minutes | Ask for a new invite |
| `invite_used` | 410 | Already redeemed | Ask for a new invite; the existing device is unaffected |
| `owner_offline` | 503 | Signing host not on the overlay | Retry later, when the owner is at the machine |
| `ip_conflict` | 409 | Reserved address already taken | Owner must reassign |
| `identity_exists` | 409 | Lighthouse already has an identity | Stop; regenerating would invalidate every peer |
| `network_mismatch` | 404 | This lighthouse serves another network | Wrong address or wrong invite |
| `sealed_payload_invalid` | 422 | Payload not openable with the presented key | Token and endpoint do not belong together |
| `rate_limited` | 429 | Too many requests | Wait `retryAfterSeconds` |
| `unsupported_version` | 426 | Client protocol too old | Upgrade the client |
| `internal` | 500 | Unexpected failure | Report with `requestId` |

Twelve codes, closed set. An implementation that invents a thirteenth has broken the contract.

## Versioning

`/v1` in the path plus `X-Client-Version`. A breaking change means `/v2`, with both served until the oldest supported client is retired; the server reports what it supports through `GET /v1/health` → `protocol`.

## Deliberately absent

- No polling or job endpoint. Fail-fast is the design, not an oversight.
- No endpoint that lists networks, hosts or invites. That is the owner's local `status`, not a remote service.
- No endpoint that accepts CA key material or asks the lighthouse to sign.
- No client-certificate authentication, because enrolled devices are exactly the ones without certificates yet.
- No web UI, no redirects to one.
