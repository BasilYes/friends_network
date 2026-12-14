# Proposal

## Why

The provider console's administrative responses must carry `Referrer-Policy: no-referrer`, which makes browsers send `Origin: null` on same-origin form POSTs. The origin guard compares every present `Origin` header to `http://` plus the request host, so it rejects that opaque `null` origin: signing in and every console mutation fail with `403 request origin rejected`, making the browser console unusable.

## What Changes

- Teach `checkOrigin` to accept the opaque `Origin: null` that browsers emit under the mandated no-referrer policy **only** when `Sec-Fetch-Site: same-origin` confirms the request is same-origin.
- Reject `Origin: null` when `Sec-Fetch-Site` is missing or names anything other than `same-origin` (so a foreign page cannot bypass the guard by suppressing its referrer).
- Keep the existing behavior for concrete origins (matching host proceeds, foreign origin rejected) and for absent `Origin` (non-browser clients proceed).
- Cover the browser flow with regression tests for login and mutations carrying `Origin: null` plus Fetch Metadata, and fix the existing skipped absent-origin subtest.
- Document the opaque-origin rule in the provider admin HTTP call page.

Semantic version bump: patch (`1.0.0` -> `1.0.1`), because this is a bug fix with no new capability or breaking change.

## Capabilities

### New Capabilities

- None. The origin guard protects existing provider administration behavior owned by `provider-control-plane`.

### Modified Capabilities

- `provider-control-plane`: adds an administrative request origin validation requirement: concrete foreign origins are rejected, and an opaque `Origin: null` is accepted only with `Sec-Fetch-Site: same-origin` so the mandated no-referrer policy does not break the console. The existing session-bound request-token and response-hardening requirements are unchanged.

## Impact

- `internal/provider/admin_security.go` — `checkOrigin` handles opaque `Origin: null` using Fetch Metadata.
- `internal/provider/admin_security_test.go` — covers `Origin: null` with same-origin, cross-site, same-site, missing, and unspecified `Sec-Fetch-Site`; repairs the skipped absent-origin check.
- `internal/integration/console_walk_test.go` — browser-like login and mutation requests carry `Origin: null` and `Sec-Fetch-Site: same-origin`.
- `docs/units/fnd/calls/admin-http.md` — documents the origin check's handling of the opaque origin produced by the no-referrer policy.
- `VERSION` — patch bump per repository versioning rules.
- No wire-type, database, migration, CLI, agent, or lighthouse changes.
