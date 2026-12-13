# Design

## Context

See `proposal.md` - Why. The current console is `internal/provider/admin.go`: three full-page `html/template` strings, handlers registered on a `http.ServeMux`, and a `render(w, status, tmpl, data)` helper. Routing uses exact paths plus a `/` catch-all, so every page is one path and there are no object addresses. Go is 1.27, so `ServeMux` method-and-wildcard patterns (`GET /networks/{name}`) are available. The server is loopback HTTP only, the build is `CGO_ENABLED=0` with no frontend toolchain, and the admin server has no client other than a browser.

## Goals / Non-Goals

**Goals:**

- One embedded template set with a shared layout, so pages differ by content rather than by duplicated `<head>` and inline CSS.
- Route table that gives networks, hosts, and lighthouses stable addresses and keeps every mutating action next to the object it affects.
- Request integrity and response headers enforced centrally, not per handler.
- Lighthouse claiming that survives a five-minute backend call without a hanging form POST.

**Non-Goals:**

- Any JSON API, frontend framework, bundler, or external asset origin.
- Changing the CLI, the administrative authentication model, invite encoding, or wire types.
- First-run setup, backup/restore, or `serve` behavior.
- Live push updates; only the claim progress view refreshes on its own.

## Decisions

### Embedded template set with layout inheritance

Move markup into `internal/provider/admin/` (`layout.html`, one file per page, `admin.css`, `admin.js`) and load it with `go:embed`. Parse once at init into a map of page templates that each `{{define}}` a `content` block, executed through a shared `layout`.

- *Why:* the current inline strings duplicate styling and cannot share navigation or a flash-message region; adding eight pages to a single `Parse` call is unmaintainable.
- *Alternative rejected:* one giant template with `{{if}}` per page - keeps the duplication and makes tests brittle.

`render` keeps its signature for handlers but takes a page name; tests can call the same helper. Template execution errors still surface as a 500 with a logged error rather than a partially written page, by rendering into a buffer first.

### Routes

```
GET  /                        overview
GET  /networks                list + create form
POST /networks                create
GET  /networks/{name}         network detail
POST /networks/{name}/delete  typed confirmation
POST /networks/{name}/ca/rotate
POST /networks/{name}/ca/retire
GET  /lighthouses             list + claim form
POST /lighthouses/claim       starts a claim job
GET  /lighthouses/claim/{job} progress page (meta refresh)
GET  /lighthouses/{id}        detail
POST /lighthouses/{id}/revoke
GET  /hosts                   all hosts, optional network filter
GET  /hosts/{id}              detail
POST /hosts/{id}/groups
POST /hosts/{id}/revoke
GET  /invites                 all invites, optional network filter
GET  /invites/{id}            one-shot link view after creation
POST /invites                 create
POST /invites/{id}/revoke
GET  /settings                identity, sessions, confirmation forms
POST /settings/identity/rotate
POST /settings/sessions/{id}/revoke
GET  /audit                   filtered view
GET  /login, POST /login, POST /logout, GET /assets/{file}
```

- *Why:* handlers stay one-per-action, object identity is in the path, and confirmation pages can be plain GETs that post to the mutating path.
- *Alternative rejected:* a single `/` with query-selected sections - that is the current model and the source of the comprehension problem.
- Naming note: network paths use the network name because it is the administrator-facing identity and is already unique; the handler resolves it to an ID. Host and lighthouse paths use IDs, which have no friendly unique name.

### CSRF token derived from the session

Issue a token as `base64(HMAC-SHA256(masterKey, "csrf:" + sessionID))`, render it as a hidden `csrf` field in every mutating form, and verify it in middleware for non-GET/HEAD methods on authenticated routes.

- *Why:* no schema change, no extra session column, stable for the session's lifetime, and bound to the session by construction. The master key never leaves the process.
- *Alternatives rejected:* a random token stored in the sessions table (migration plus cleanup); double-submit cookie (weaker against subdomain-style attacks and unnecessary on loopback).
- Login is exempt because no session exists yet, and it is already rate-limited. `SameSite=Strict` stays.
- As defense in depth, a state-changing request whose `Origin` header is present and not the admin origin is rejected before the token check.

### Central security headers

A wrapper around the admin mux sets `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'`, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: no-referrer` on every admin response, including login and static assets.

- *Why:* one place to audit, and the policy forbids the inline styles and scripts that the current pages use, which forces the asset move rather than allowing drift.
- *Consequence:* confirmation and copy behavior must live in `admin.js`, not inline handlers.

### Claim jobs in memory

`POST /lighthouses/claim` validates the form, creates a job ID, stores `{id, network, state, err, lighthouseID}` in a `Server`-owned map under a mutex, and launches `ClaimLighthouse` in a goroutine using `context.WithoutCancel(r.Context())` plus a six-minute deadline. It then redirects to `/lighthouses/claim/{job}`, which renders pending, failed, or done and redirects to the lighthouse page on success.

- *Why:* the claim dials out with a 10s dial timeout and a 5-minute client timeout; blocking a form POST risks browser and proxy timeouts and gives no progress.
- *Alternative rejected:* a JavaScript fetch with polling - more moving parts, and the page already has to handle a page reload.
- *Alternative rejected:* persisting jobs - there is no need to resume a claim after restart, and job state would leak into the database.
- Job map entries are deleted when the page observes a terminal state or after ten minutes, whichever comes first.
- One pending job per network is allowed; a second submission for the same network while a job is pending is refused with an instructive message.

### Confirmation model

Revocations and deletions post from a confirmation page (`GET` confirm route is not added; the object page contains a confirmation form) with a hidden expected value; network deletion and identity rotation additionally require the administrator to type the network name or `rotate`.

- *Why:* typed confirmation is reserved for operations whose damage is broad and irreversible; making every revoke typed trains the administrator to ignore the field.
- The typed value is checked server-side against the object name, not in JavaScript.

### Data assembly and new queries

One `consoleData` struct per page assembled in the handler, querying only what the page shows. Two store additions:

- `ListAllInvites(ctx)` - the invites view is global, and `ListInvites` requires a network name.
- `ListSessions(ctx)` - settings lists active sessions; `GetSession` returns one.

Host views use `HostStatuses` (already returns `Stale`) instead of `ListHosts`, so the console and CLI agree on staleness. Per-network pages reuse `ListHosts(ctx, networkID)`, `ListCAs`, `ListLighthouses(ctx, networkID)`, and `TransferEndpoints`.

- *Why:* the current invite link `/invites?network=` is broken because it passes an empty name into `GetNetworkByName`; a global query removes the failure mode instead of special-casing it.
- Scale is a handful of networks and hosts, so per-network queries on the detail page are acceptable; no caching layer is introduced.

### Navigation and overview derivation

The overview queries networks, lighthouses, hosts, and the expiry threshold, then picks the first applicable step: create network, claim lighthouse, create invite, or show inventory. Counts and badges are computed in Go, not in templates.

- *Why:* the provisioning chain is a rule about system state, and duplicating it in template conditionals would drift from the backend's own refusals.

### Presentation

CSS custom properties with a `prefers-color-scheme: dark` block, a single-column layout under ~720px, tables that scroll horizontally rather than reflow, semantic landmarks, and visible focus styles. The invite confirmation view uses `admin.js` for clipboard copy with a text-selection fallback.

- *Why:* a self-hosted console is often opened on a laptop over SSH forwarding or on a phone on the same LAN; nothing here requires new dependencies.

## Risks / Trade-offs

- **Claim succeeds server-side but the provider restarts before recording it** -> the job view is gone and the lighthouse may be provisioned without a stored registration. Mitigation: the progress page persists nothing by design; document that a claim interrupted by a restart should be checked with `fnd lighthouse ls`, and that the claim code is single-use so a retry may be rejected with an actionable message. This is inherent to the existing claim protocol, not introduced here.
- **Goroutine and map growth from repeated claims** -> jobs are removed on terminal observation or after ten minutes, and only one pending job per network is allowed.
- **CSRF enforcement breaks any existing scripted admin POST** -> there is no HTTP admin client in the repo or docs; the only consumer is the browser. Tests are updated in the same change.
- **Template refactor regresses pages while tests only assert a few strings** -> add one rendering test per page plus a "no external origin" assertion over rendered HTML, and keep the existing behavioral assertions.
- **CSP breaks inline styles during migration** -> all styling moves to the embedded stylesheet in the same step; the policy is applied only after pages are converted, so intermediate commits stay functional.
- **Typed confirmation is annoying** -> limited to network deletion and identity rotation; everything else uses a plain confirm form.

## Migration Plan

No database migration and no wire change. The console and CLI share the database, so both remain usable throughout. Landing order matters: embed assets and layout first, add routes and pages, then enable CSRF and the CSP wrapper once every form and page is converted. Rollback is restoring the previous binary; no state is written by the console beyond the same service calls the CLI already makes.

## Open Questions

- Whether host and lighthouse views should auto-refresh without a manual reload; deferred because it needs a decision about polling versus push and does not affect the specs.
- Whether invite creation should later offer a QR code for phone enrollment; deferred as a separate capability.
