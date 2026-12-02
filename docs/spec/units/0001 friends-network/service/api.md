# friends-network — API

The control service exposes exactly one public listener on the lighthouse. This file is the contract: every method, its credential, its fields, and its failure codes. When an implementation and this document disagree, the implementation is wrong until this file is amended in the same change.

## Transport

- HTTPS, default port `8443`, path prefix `/v1`, JSON bodies, UTF-8.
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

- `X-Client-Version` — required on `POST /v1/enroll` and `POST /v1/relay/sign`, format `1.<n>`. Checked before any relay so a stale client fails in milliseconds instead of after a round trip.
- `Retry-After` — present on every `429`, in seconds.

## GET /v1/health

Liveness and version. Must not reveal network membership, certificate details, or whether an owner host is online.

**Response 200**

```json
{ "status": "ok", "version": "0.1.0", "protocol": "1.0", "uptimeSeconds": 4213 }
```

`status` is `ok` or `degraded`. `degraded` means the process is up but cannot serve enrollment — for example no certificate installed yet, or no overlay interface.

## GET /v1/identity?network=<name>

First step of bootstrap. Returns the lighthouse public key, its TLS digest, its static address, and a single-use nonce.

**Query**

| Field | Type | Notes |
|---|---|---|
| `network` | string, 1-64 chars | The network the caller believes it is bootstrapping. Mismatch returns `404 network_mismatch`. |

**Response 200**

```json
{
  "networkName": "acme",
  "publicKey": "b3BlbnNzaC1rZXktdjEAAAAABG5vbmU…",
  "tlsSpkiSha256": "9f2c1e…64 hex…",
  "staticIp": "203.0.113.10",
  "port": 8443,
  "nonce": "6f1d0c9a…32+ chars…",
  "nonceExpiresAt": "2026-12-01T13:05:00Z"
}
```

The caller **must** compare `publicKey` with the key inside the bootstrap token. A mismatch aborts bootstrap with no certificate issued.

**Errors:** `404 network_mismatch`, `409 identity_exists` (a certificate is already installed; regeneration is refused), `429 rate_limited`.

## POST /v1/bootstrap-proof

Second step: the lighthouse signs the nonce, proving it holds the private key for the public key in the token.

**Request**

```json
{ "nonce": "6f1d0c9a…" }
```

**Response 200**

```json
{ "signature": "MEUCIQ…base64…", "publicKey": "b3BlbnNzaC1r…" }
```

The caller verifies `signature` over the nonce bytes with the token's key. Invalid signature means the endpoint is not the intended lighthouse: abort, issue nothing.

**Errors:** `400 invalid_request`, `410` nonce expired or already used, `429 rate_limited`.

## POST /v1/bootstrap-certificate

Third step: deliver the lighthouse's certificate, sealed so only the holder of the token's private key can open it.

**Request**

```json
{ "sealedCertificate": "base64 sealed box…" }
```

The sealed payload contains: `certificatePem`, `caPem`, `networkName`, `hostName`, `overlayIp`, `groups`, `caFingerprint`.

**Response 200**

```json
{
  "status": "installed",
  "certificateSha256": "4a7d…64 hex…",
  "networkName": "acme",
  "overlayIp": "10.42.0.2"
}
```

On success the lighthouse writes its identity, renders its Nebula config, and starts the tunnel. It never receives `ca.key`; the service asserts that file is absent before any signing path runs.

**Errors:** `400 invalid_request`, `409 identity_exists`, `422 sealed_payload_invalid`.

## POST /v1/enroll

Redeem an invite. Synchronous: the certificate, an error, or `503 owner_offline`. There is no queue, no polling endpoint, and no way to submit a request for later.

**Request**

```json
{
  "inviteToken": "fnet1_…opaque, 32-256 chars…",
  "publicKey": "base64 Ed25519 public key…",
  "hostName": "anas-laptop"
}
```

`hostName` is a proposal. When the invite named a device, the invite wins and the difference is recorded. Any other field is rejected — `additionalProperties: false` in spirit: unknown keys are `400 invalid_request`.

**Response 200**

```json
{
  "certificatePem": "-----BEGIN NEBULA CERTIFICATE-----…",
  "caPem": "-----BEGIN NEBULA CERTIFICATE-----…",
  "caSha256": "c1d2…64 hex…",
  "hostName": "anas-laptop",
  "overlayIp": "10.42.0.7",
  "groups": ["friend"],
  "networkName": "acme",
  "expiresAt": "2027-03-01T12:00:00Z",
  "requestId": "req_01HX…"
}
```

The device **must** verify the chain against the CA fingerprint from its invite and discard the result on mismatch, writing no config. `requestId` is for log correlation only; it cannot be used to retrieve anything later.

**Errors:** `400 invalid_request`, `401 invalid_token`, `409` already enrolled or `ip_conflict`, `410 invite_expired` / `invite_used`, `426 unsupported_version`, `503 owner_offline`, `429 rate_limited`.

## POST /v1/relay/sign

Lighthouse → owner fnet, over the overlay only. Same body and same result as `/v1/enroll`, minus the transport. The signing host rejects any source that is not the expected lighthouse certificate (`403`), and applies expiry, single-use and address rules inside one transaction, writing one audit row per signature.

**Errors:** `401 invalid_token`, `403 forbidden`, `409` conflict, `410` dead invite.

## Error shape

Every non-2xx response is:

```json
{
  "code": "invite_expired",
  "message": "This invite has expired. Ask the owner for a new one.",
  "retryAfterSeconds": 0,
  "requestId": "req_01HX…"
}
```

`message` is one sentence a friend can act on, and never contains a token, key material, or internal path.

### Codes

| Code | HTTP | Meaning | What the client should do |
|---|---|---|---|
| `invalid_request` | 400 | Body malformed or fails validation | Fix the call; do not retry unchanged |
| `invalid_token` | 401 | Token unknown or not valid in this network | Ask for a new invite |
| `invite_expired` | 410 | Past its 15 minutes | Ask for a new invite |
| `invite_used` | 410 | Already redeemed | Ask for a new invite; existing device is unaffected |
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

`/v1` in the path plus `X-Client-Version`. A breaking change means `/v2` and both served until the oldest supported client is retired; the server reports what it supports through `GET /v1/health` → `protocol`.

## Deliberately absent

- No polling or job endpoint. Fail-fast is the design, not an oversight.
- No endpoint that lists networks, hosts or invites. That is the owner's local `status`, not a remote service.
- No endpoint that accepts CA key material or asks the lighthouse to sign.
- No client-certificate authentication, because enrolled devices are exactly the ones without certificates yet.
- No web UI, no redirects to one.
