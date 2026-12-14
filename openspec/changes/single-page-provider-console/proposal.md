# Proposal

## Why

The console spreads a friends-scale deployment — a few networks, a handful of hosts — across fourteen authenticated routes, so an administrator has to hunt through the nav to see the whole picture. The entire dataset fits comfortably in one scroll, and the admin's stated workflow is "look at everything at once," not "navigate between collections."

## What Changes

- Collapse the authenticated console into a single server-rendered page: guided next-step and inventory counts at the top, one block per network (its CAs, lighthouses, hosts, and invites inline), then audit and settings at the bottom.
- Replace per-object detail pages with expandable rows anchored at stable in-page anchors (`#network-<name>`, `#host-<id>`, `#lighthouse-<id>`, `#invite-<id>`); a sticky topbar with a scroll-spy section index replaces the nav bar.
- Present the one-shot invite link in an inline panel in the invites area of the page load that created it, instead of a dedicated confirmation view.
- Report lighthouse claim progress inline via a small same-origin poll instead of a meta-refreshing progress page; claim state stays in memory only.
- **BREAKING** (console routes only, loopback admin UI): the authenticated page routes (`/networks`, `/hosts`, `/hosts/{id}`, `/networks/{name}`, `/lighthouses`, `/lighthouses/{id}`, `/lighthouses/claim/{job}`, `/invites`, `/invites/{id}`, `/settings`, `/audit`) are removed; all authenticated rendering moves to `GET /` with anchors. Nothing outside `internal/provider` references these routes; the CLI, agent API, invite/enrollment links, and the sign-in page are unaffected.
- Densify the layout (dashboard spacing scale), add smooth scrolling with `scroll-margin-top` compensation and a `prefers-reduced-motion` opt-out, restyle both color schemes — dark as layered slate (`#0F172A` background, `#1B2336` surfaces, status-green accents) and light as cool paper (`#F8FAFC` background, white surfaces, sky-blue `#0369A1` accent) — and adopt Inter for console typography, embedded as woff2 and served same-origin from `/assets` (no external origins, the console stays fully self-contained and offline-renderable).

## Capabilities

### New Capabilities

- None. The single-page organization is a requirement of the existing `provider-admin-ui` capability rather than a separate capability, so one spec continues to own the console's behavior.

### Modified Capabilities

- `provider-admin-ui`: the console collapses to a single page. "Object pages" is renamed and reworded to object anchors with expandable rows; "One-shot invite presentation" presents the link in an inline one-shot panel; "Asynchronous lighthouse claim" reports progress in place instead of on a claim page; "Guided overview" anchors the summary at the top of the page; "CA lifecycle visibility", "Host lifecycle visibility", and "Network selection without free text" keep their behavior with page-path wording updated for the single-page layout; and a new "Single-page console presentation" requirement is added. Identity and session management, audit filtering, destructive operation confirmation, and self-contained presentation are untouched.

## Impact

- `internal/provider/admin.go` — route table collapses to `GET /` plus the existing POST mutation endpoints; redirect targets become anchored.
- `internal/provider/admin_console.go`, `admin_hosts.go`, `admin_invites.go`, `admin_lighthouses.go`, `admin_settings.go` — per-page data assembly is refactored into section assemblers composed into one page render; POST handlers keep their logic, guards, and CSRF model.
- `internal/provider/admin/templates` — fourteen page templates collapse to a login template, a console template with per-network and per-row partials, and a not-found template; `admin.css` gains denser spacing, sticky-index, and scroll-margin rules; `admin.js` grows a scroll-spy, anchor-expansion, and claim-poll (~100 lines total, same-origin).
- Provider admin tests (`admin_test.go`, `admin_pages_test.go`, per-area `admin_*_test.go`) — assertions move from per-route URLs and pages to single-page sections, anchors, and expandable rows. This is the bulk of the implementation effort.
- No API, wire-type, database, migration, CLI, or deployment changes; `docs/api-v1.md` and its fixtures are untouched because the console is not part of the host-facing API contract. `docs/provider.md`'s admin console route table is updated to the single-page layout.
