# Lighthouse admin HTTP

Owner: fnl
Callers: fnl CLI, operator over an SSH tunnel
Processes: processes/claim.md, processes/revocation.md

The operator admin endpoint is a small unauthenticated HTTP API bound to
`127.0.0.1:9444` by default. It must stay loopback-only: it has no
authentication, so exposing it grants operator control to anyone who can reach
it. Remote administration uses an SSH forward or a private VPN.

## Routes

| Method | Path | Parameters | Response | Notes |
| --- | --- | --- | --- | --- |
| GET | `/status` | — | `200` `Status` JSON | Instance ID, name, public host, UDP range, claim readiness, bindings, pending claims. |
| GET | `/claims` | — | `200` pending-claim list | Empty list when approval mode has nothing pending. |
| POST | `/claims/accept` | `id` query | `200 {"status":"approved"}`; `400` missing id; `409` with `{"error":...}` | Creates the binding and answers the waiting provider. |
| POST | `/claims/reject` | `id` query | `200 {"status":"rejected"}`; `400` missing id; `409` with `{"error":...}` | Clears the claim code and refuses the provider. |
| POST | `/revoke` | any of `id`, `network`, `all=1` | `200 {"status":"revoked","bindings":[...]}`; `409` with `{"error":...}` | With several bindings and no selector, refuses and names the selectors. |
| GET | `/claim-code` | `ttl` query, parsed as a Go duration | `200 {"claim_url":...,"expires_at":...}`; `400` invalid ttl; `500` state write failure | Rotates the active claim code. |
| GET | `/` | — | `200` text header plus `Status` JSON | Human-readable instance summary; any other path is `404`. |

That is the whole route table: seven handlers. There is no UI, no session, and no
request token.

## Semantics

- `/claim-code` mints a new code and invalidates the previous one immediately.
  It defaults to one hour; a positive Go duration is accepted, for example
  `--ttl 30m` from the CLI.
- Approving a pending claim runs the same allocation path as an automatic claim.
  A duplicate network or exhausted port range is reported as `409` and the
  provider receives the real error.
- Revoking closes only the selected binding (or all), stops its Nebula process,
  closes its transfer listener, and drops its cache. It never mints a
  replacement claim code.
- The admin endpoint reads state over the running `fnl serve` process. When
  `serve` is not running, `fnl status` falls back to reading local state, while
  `fnl health` reports the control plane unreachable.

## Failure behavior

- Unknown path: `404`.
- An internal state write failure in `/claim-code`: `500` with an error object.
- A selector that matches no binding: `409` with the error text.
- Requests are small JSON or empty bodies; there is no streaming endpoint.
