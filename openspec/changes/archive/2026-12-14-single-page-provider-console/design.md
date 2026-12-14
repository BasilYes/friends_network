# Design

## Context

The console today is fourteen server-rendered Go templates behind session + CSRF guards on a loopback-only listener, with flash messages via query parameters and a meta-refresh claim progress page. See `proposal.md - Why` for the motivation; the constraint set that shapes this design:

- Self-contained presentation is spec-mandated: no external origins, must render offline (`provider-admin-ui - Self-contained presentation`).
- Every store entity (CA, host, lighthouse, invite) is scoped to a `NetworkID`; lighthouses list with a network filter. The data model is network-centric.
- All POST mutation handlers, the `guard` origin/CSRF model, session handling, and the in-memory one-shot invite link hold (`holdInviteLink`/`takeInviteLink` with TTL) already satisfy requirements that carry over unchanged.
- Friends-scale deployment: a few networks, ~10 hosts, local SQLite — every render's full query set is microseconds.

## Goals / Non-Goals

**Goals:**

- One authenticated page: guide and counts on top, one section per network (CAs, lighthouses, hosts, invites, delete), then audit and settings.
- Stable in-page anchors with expandable rows replacing object detail pages; deep links (`#host-<id>`) expand and scroll to the object.
- Claim progress reported in place without a meta-refreshing progress page.
- Keep the existing token architecture, dual-scheme adaptation, and near-zero-JS posture; adopt Inter (embedded) for typography, a layered slate dark scheme, and a refreshed light scheme.

**Non-Goals:**

- No SPA, no client framework, no JSON API for the console, no external assets or dependencies.
- No changes to POST business logic, CSRF/origin guards, session handling, store schema, wire types, CLI, or the host-facing API contract.
- No undo for destructive operations; revocations and rotations publish outward and are irreversible — tiered confirmation stays.
- No redesign of the sign-in and not-found pages beyond what the layout merge requires.

## Decisions

**1. Single server-rendered page, not an SPA.** One template composition per load; mutations stay plain HTML form POSTs redirecting back to `/?message=...#anchor` (query carries the flash, fragment positions the viewport). Rationale: keeps the session/CSRF/flash model, embedded-template architecture, and makes test assertions adapt rather than be rebuilt. Alternative rejected: SPA with hash routing and a JSON API — rebuilds the auth/test posture around `fetch`, needs hand-rolled templating with no framework allowed, and reverses ~3.6k lines of handler tests for no scale-driven reason.

**2. Network sections as the page spine.** Each network renders one section containing its CAs, lighthouses, hosts, invites, and delete form — today's `network.html` content, composed per network. Rationale: the store scopes every entity to `NetworkID`, so entity-type sections would duplicate scoping logic and re-fragment the view the admin asked to unify. The guided next-step and counts render once above the sections; audit and settings render once below.

**3. Expandable rows via native `<details>` elements.** Each host, lighthouse, and invite row is a `<details>` whose `<summary>` is the row; detail content renders inside. Rationale: native keyboard and focus semantics for free, satisfies keyboard-navigation and focus-ring rules with zero custom toggle JS; the existing `focus-visible` styles already pass. A small script (~30 lines) expands and scrolls to the object when the page loads with an object anchor. Alternative rejected: custom accordion components — more JS, self-inflicted accessibility risk.

**4. Claim progress via a same-origin fetch poll.** `POST /lighthouses/claim` still starts the job and redirects; the console renders an in-place progress panel that polls a claim-status endpoint (~40 lines of Go returning a small JSON or HTML fragment) until completion, rejection, or expiry, then swaps to the claimed lighthouse's expanded row (or the actionable error). Rationale: no full-page reload, so open `<details>` rows are preserved during claims. Alternatives rejected: meta refresh (reloads the entire page every few seconds and collapses open rows — the tiebreaker); SSE/WebSocket (new listener machinery for a seconds-long job). Claim job state stays in memory with its existing TTL; nothing persisted across restarts.

**5. Sticky topbar with a scroll-spy section index.** The nav bar is replaced by a sticky topbar whose section links (Overview, per-network anchors, Audit, Settings) highlight the section currently in view via an IntersectionObserver-style check (~30 lines). `html { scroll-behavior: smooth }` plus `scroll-margin-top` on every anchored element so the sticky bar never obscures a target; `prefers-reduced-motion` disables smooth scrolling. Rationale: orientation without navigation; active-state indication is an observable spec scenario.

**6. Inter typography (embedded) and refreshed dual-scheme color, densified on the existing token architecture.** Color direction: the dark scheme becomes layered slate — `#0F172A` page background, `#1B2336` raised cards, `#272F42` muted fills, `#475569` borders, near-white text at 7:1+ contrast, and status-green accents (`#22C55E`) — the engine's product-type palette for this console class ("Dark tech + status green"). OLED true-black is explicitly rejected: the administrator judged it too dark — near-black surfaces lose card elevation and read as a void on non-OLED panels, while slate keeps layers legible. The light scheme is refreshed rather than kept: from flat `#f6f7f9` to a cooler, more characterful paper — `#F8FAFC` background, white cards, `#E2E8F0` borders, sky-blue `#0369A1` accent (the engine's "Professional navy + blue CTA" row) — with semantic ok/err/warn/danger re-tuned per scheme (`#16A34A`/`#DC2626`/amber-class on light, brighter variants on dark). `color-scheme` is declared per scheme so native controls match, and the console remains preference-driven per the self-contained presentation requirement. Typography: Inter for headings and body (the Inter+Inter dashboard pairing — one family, weight-driven hierarchy), embedded as static woff2 weights 400/500/600 via `//go:embed` and served from `/assets` behind same-origin `@font-face` rules, falling back to the system stack; fingerprints and addresses stay `ui-monospace`. The engine's Google Fonts import is rejected as an external origin — embedding is what makes Inter spec-compliant (self-contained, offline-renderable), at a cost of roughly 100–150KB of binary weight; the SIL OFL license text ships alongside the font files. Spacing tightens toward dashboard density (compact card padding, row heights) so repeated network sections fit one glance. Alternatives rejected: `@import`-ed Google Fonts (spec violation), a font stack naming Inter without embedding (renders Inter only on machines that happen to have it — non-deterministic), the full variable font (~300KB for weights this console does not use), and a second font family for code text (doubles embedded weight for marginal gain). CSS-only transitions (with `prefers-reduced-motion` respected) remain the whole motion budget.

**7. Route collapse without redirects.** The authenticated GET routes are removed; `GET /{$}` renders the console and `GET /` stays not-found. No transition redirects: nothing outside `internal/provider` references the old paths (verified — `scripts/smoke.sh` drives the CLI, `fnd` prints only the base admin URL, `docs/api-v1.md` is the host-facing contract). The console is loopback-only and single-admin; muscle memory is the only casualty.

**8. One-shot invite link stays in-memory and renders in place.** `POST /invites` keeps the existing hold-with-TTL; the redirect lands at the creating network's invites anchor, where the one-shot panel renders the held link on that load only. A reload or later view consumes nothing new — `takeInviteLink` semantics are untouched, so the "shown once" guarantee is preserved by the same mechanism, now without a dedicated URL to reason about.

## Risks / Trade-offs

- [Test churn is the bulk of the effort] → Per-area test files (`admin_test.go`, `admin_pages_test.go`, `admin_*_test.go`) assert per-route URLs, pages, and redirect targets. Migrate file by file: section presence, anchors, expandable-row detail, and anchored redirect targets. The broken-template smoke test in `admin_pages_test.go` adapts to the composed page.
- [Open `<details>` state is lost on the only full-page reload — a mutation] → Acceptable by design: mutation redirects land at the affected object's anchor, which auto-expands exactly the relevant row.
- [Aggregated render cost grows with entity count] → Friends-scale assumption; all queries are local SQLite. If a provider grows far beyond this, sections can be lazy-composed later — explicitly out of scope.
- [Scroll-spy and poll JS could creep] → Hard budget: `admin.js` stays under ~150 lines, no framework, same-origin CSP unchanged; anything beyond scroll-spy, anchor expansion, copy buttons, and the claim poll triggers a design revisit.
- [Embedded Inter adds roughly 100–150KB to every binary] → Three static woff2 weights, no italics, OFL notice shipped alongside; acceptable for a self-hosted tool, and no size budget governs the artifacts elsewhere.
- [Removing routes breaks existing bookmarks] → Loopback-only console, one admin, one URL to bookmark henceforth.

## Migration Plan

Single-binary deployment as usual (`make build`, `make deb/rpm`); no state, schema, wire, or config migration. Rollback: deploy the previous binary — old routes and templates return, nothing about the new page persists server-side beyond ordinary provider state.
