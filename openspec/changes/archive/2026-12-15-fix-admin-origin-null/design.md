# Design

## Context

See `proposal.md` - Why. The admin layer wraps every response, including the sign-in page and console HTML, with `Referrer-Policy: no-referrer`, required by the `provider-control-plane` hardening requirement. Browsers that honor that header serialize the Origin of same-origin form POSTs as the opaque value `null`, so the existing guard's equality test against `http://` plus the request host rejects legitimate sign-ins and mutations.

The guard is defense in depth: sign-in is protected by credentials and rate limiting, and authenticated mutations by `SameSite=Strict` plus the session-bound request token. It still rejects naive cross-site form posts and protects the sign-in route, which has no request token.

## Goals / Non-Goals

**Goals:**
- Let modern browsers submit sign-in and console forms under the mandated no-referrer policy.
- Keep rejecting foreign-origin state-changing requests, including pages that suppress their referrer to obtain an opaque origin.
- Make the decision explicit in tests and documentation.

**Non-Goals:**
- Changing CSP, framing, or the no-referrer policy.
- Changing session, CSRF-token, or rate-limiting behavior.
- Adding proxy/TLS-aware host rewriting or trusting `Forwarded`/`X-Forwarded-*` headers.
- Supporting browsers that neither send `Sec-Fetch-Site` nor omit `Origin` on form posts.

## Decisions

- **Accept opaque origin only with Fetch Metadata.** When `Origin` is `null`, proceed only if `Sec-Fetch-Site` is `same-origin`; reject when `Sec-Fetch-Site` is missing or any other value (`same-site`, `cross-site`, `none`). `Sec-Fetch-Site` is a forbidden request header set by the browser, so page markup or script cannot forge it. This fixes the console while keeping the guard meaningful.
  - Alternatives rejected: accepting `null` unconditionally, because any foreign page could obtain `null` with a no-referrer meta tag or sandboxed frame; relaxing or removing the no-referrer header, because the capability spec mandates it.
- **Keep handling of other origins as today.** Absent `Origin` proceeds for non-browser clients; a concrete origin is compared case-insensitively against the request host as before. Broadening host normalization or scheme handling is left out of this fix.
- **Keep the guard in one place.** Both sign-in and guarded mutations already call the same helper; the change applies there rather than adding route-specific exceptions.

## Risks / Trade-offs

- [Legacy browsers that emit `Origin: null` without `Sec-Fetch-Site` cannot submit forms] -> Modern Chromium, Firefox, and Safari send Fetch Metadata; non-browser clients normally omit `Origin`, which still proceeds. Revisit only if a supported browser needs it.
- [Cross-site attacker page suppresses its referrer and gets `Origin: null`] -> Its `Sec-Fetch-Site` remains `cross-site` or `same-site` and is rejected; authenticated mutations also require the unreadable session-bound token.
- [Login rate-limit behavior changes] -> Foreign pages are rejected by their Fetch Metadata before the handler runs; the existing per-IP login limit is unchanged for requests that pass.
- [Docs drift from behavior] -> Update `docs/units/fnd/calls/admin-http.md` alongside the tests that exercise the browser flow.
