# Provider admin HTTP

Owner: fnd
Callers: operator browser, fnd CLI (indirectly through the shared service layer)
Processes: processes/claim.md, processes/ca-rotation.md, processes/identity-rotation.md, processes/revocation.md

The provider's only listener is its loopback admin console at
`http://127.0.0.1:8444`. It is a server-rendered single-page console plus one
JSON status endpoint. There is no device-facing HTTP API.

## Authentication

- A signed-in session is a cookie (`friendsnet_session`, HttpOnly, SameSite
  Strict) backed by a database session row with a 12-hour expiry.
- `GET /login` and `POST /login` are public. Sign-in checks the admin password
  and a current TOTP code, is origin-checked, and is rate-limited to ten attempts
  per minute per remote IP. Failure renders the sign-in page with `401`.
- Every other route requires a live session; without one, the response is a
  `303` to `/login`.
- Every state-changing route additionally checks the request `Origin` against the
  request host and a session-bound token submitted as the `csrf` form field. The
  mandatory no-referrer policy makes browsers send the opaque `Origin: null` on
  same-origin form POSTs; it is accepted only when Fetch Metadata reports
  `Sec-Fetch-Site: same-origin`, and rejected when `Sec-Fetch-Site` is missing or
  names another value.
- The console renders its own CSS, JS, and fonts; responses carry a same-origin
  content security policy, no framing, and no referrer.

## Routes

| Method | Path | Form fields | Response | Session |
| --- | --- | --- | --- | --- |
| GET | `/login` | — | `200` sign-in page | public |
| POST | `/login` | `password`, `totp` | `303 /` on success; `401` sign-in page on failure; `429` over the rate limit | public |
| GET | `/assets/{file...}` | — | `200` allowlisted asset; `404` otherwise | public |
| POST | `/logout` | — | `303 /login`, cookie cleared | required |
| GET | `/{$}` | — | `200` single console page | required |
| GET | `/` | — | `404` console not-found page for unknown paths | required |
| GET | `/claims/{id}/status` | — | `200` claim state JSON; `404` unknown job | required |
| POST | `/networks` | `name`, `groups` | `303` to the new network anchor, or `400` re-rendered console | required |
| POST | `/networks/{name}/delete` | `confirm` (typed network name) | `303` overview with success or refusal | required |
| POST | `/networks/{name}/ca/rotate` | — | `303` network anchor with the new fingerprint | required |
| POST | `/networks/{name}/ca/retire` | — | `303` network anchor, or refusal naming dependent hosts | required |
| POST | `/lighthouses/claim` | `network`, `link` | `303` network anchor; background claim starts | required |
| POST | `/lighthouses/{id}/revoke` | `confirm=revoke` | `303` network section with outcome | required |
| POST | `/hosts/{id}/groups` | `groups` | `303` host anchor with the new expiry | required |
| POST | `/hosts/{id}/revoke` | `confirm=revoke` | `303` host anchor; blocklist updated | required |
| POST | `/invites` | `network`, `name`, `groups`, `days` | `303` invite anchor; link shown once | required |
| POST | `/invites/{id}/revoke` | `confirm=revoke` | `303` invite anchor | required |
| POST | `/settings/identity/rotate` | `confirm=rotate` | `303` settings with the new fingerprint | required |
| POST | `/settings/sessions/{id}/revoke` | `confirm=revoke` | `303` settings; self-revocation signs out | required |

That is the complete table: nineteen route registrations, including the public
sign-in and asset routes.

## Behavior notes

- **Mutations are form POSTs** that redirect (`303`) to the console at the
  affected object's anchor with a `message=` or `error=` flash. Browsers strip
  fragments, so the server also receives the anchor as `at=`.
- **Destructive actions require confirmation** in the submitted form:
  deleting a network requires typing its name; identity rotation requires typing
  `rotate`; host, invite, lighthouse, and session revocation require
  `confirm=revoke`. An unconfirmed request changes nothing.
- **Invite links are shown once.** Only the token hash is stored. The console
  holds the freshly created link in memory for the first render at the invite
  anchor; later renders show identity, expiry, proposed name, groups, and status
  but never the link.
- **Claims run in the background.** `POST /lighthouses/claim` starts an
  in-memory job with a bounded deadline. `GET /claims/{id}/status` reports
  `pending`, `done` with a lighthouse ID, or `failed` with the actionable error.
  One pending claim per network; progress is never persisted, so a restart
  reports `404` and the operator checks `fnd lighthouse ls`.
- **The console is same-origin only.** Cross-site form posts are rejected by the
  origin check and the session-bound token, beyond what SameSite cookies provide.
  Requests without an `Origin` proceed for non-browser clients; the opaque
  `Origin: null` produced by the no-referrer policy is accepted only with
  same-origin Fetch Metadata.
