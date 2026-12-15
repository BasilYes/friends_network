# `claim` — lighthouse claim endpoint

Owner: fnl
Callers: fnd
Processes: processes/claim.md

This is the provider-to-lighthouse bootstrap call. A provider posts a claim code
and a network to a lighthouse's public claim listener; the lighthouse binds that
network to the instance and returns the ports the provider will use.

## Transport

- Listener: `claim_addr`, default `0.0.0.0:9443`.
- TLS 1.3 only, with `RequestClientCert`. A provider presents its control-plane
  certificate; the claim handler requires it.
- The provider verifies the lighthouse's self-signed certificate against the
  pin carried in the claim URL before sending anything.
- Request: `POST /v1/claim`, JSON body. Any other method is `405`.
- Every other path on this listener answers `404`; a `CONNECT` request is routed
  to the [tunnel](tunnel.md) handler instead.

The request and response schemas are in
[`../../../shared/claim-messages.md`](../../../shared/claim-messages.md).

## Admission

1. **Client certificate.** Missing peer certificate is `401 unauthorized`.
2. **Rate limit.** Attempts per remote IP are limited by `claim_rate_limit` in
   `claim_rate_window_seconds` (defaults 10 per 60 seconds). Over the limit is
   `429 rate_limited`.
3. **Body and version.** The provider fingerprint is taken from the peer
   certificate. A body that fails strict decoding or carries another API version
   is `400`, with `incompatible_version` for the version case.
4. **Claim code.** The instance must have an active code and the presented code's
   hash must match. No active code or a mismatch is `403 forbidden`; an expired
   code is cleared and answered `410 expired`.
5. **Single binding per network.** A network ID may be bound at most once per
   instance. A duplicate is `409 conflict` and leaves the existing binding
   untouched.
6. **Approval mode.** With `claim_require_approval`, the attempt becomes a pending
   claim. More than `max_pending_claims` pending claims is `429 rate_limited`.
   The request waits up to five minutes for `fnl claim accept|reject`; a timeout
   is `408 unavailable`, a rejection `403 forbidden`, and an approval-time
   allocation failure `409 conflict`.
7. **Allocation.** The first free transfer port and UDP port are reserved. A
   transfer port that cannot be bound or an exhausted range is `503 unavailable`.

## Success

The lighthouse persists the binding, clears the claim code, starts the transfer
listener on the new port, and answers `200` with an approved
`ClaimResponse`. The provider then opens a tunnel for that binding and sends
`provision`; the binding's Nebula instance starts only after provisioning.

## Claim codes

- First-run state creation by `fnl serve` never mints a code.
- `fnl claim code [--ttl]` rotates any previous code, stores only its hash, and
  prints the single-use `friendsnet-lighthouse://claim?...` URL. Default TTL is
  one hour.
- Only one code is active at a time; minting a new one invalidates the previous
  code immediately.
- A successful claim, an explicit rejection, or expiry clears the code.

## Failure modes

| Condition | Status | Code |
| --- | --- | --- |
| No client certificate | 401 | `unauthorized` |
| Unsupported version | 400 | `incompatible_version` |
| Malformed body | 400 | `bad_request` |
| No active code / wrong code | 403 | `forbidden` |
| Expired code | 410 | `expired` |
| Network already bound | 409 | `conflict` |
| Too many attempts or pending claims | 429 | `rate_limited` |
| Transfer or UDP range exhausted | 503 | `unavailable` |
| Approval timed out | 408 | `unavailable` |

The claim page's operational steps are in [../setup.md](../setup.md); the
sequence is in [../../processes/claim.md](../../../processes/claim.md).
