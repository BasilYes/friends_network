# Tasks

## 1. Console page composition

- [x] 1.1 Compose one console data struct (guided next-step, counts, per-network sections with CAs/lighthouses/hosts/invites, audit, settings) from the existing per-area store queries, and verify a table test in `admin_console_test.go` renders two networks as two complete sections
- [x] 1.2 Collapse the authenticated templates into `layout.html` + `console.html` with per-network and per-row partials (hosts, lighthouses, invites as `<details>` rows with `<summary>` row markup), and verify the render test in `admin_pages_test.go` asserts section anchors and row ids for the composed page, including the broken-template error path
- [x] 1.3 Collapse `adminRoutes` to `GET /{$}` plus the unchanged POST mutation endpoints; remove the per-object GET routes and page constants; and verify route assertions in `admin_test.go` pass with unknown paths served by the not-found handler
- [x] 1.4 Change every POST redirect target to `/?message=...#<anchor>` (query carries the flash, fragment positions the page) and verify the guard/CSRF redirect assertions in `admin_test.go` and the per-area handler tests expect the anchored targets
- [x] 1.5 Update the admin console section of `docs/provider.md` (route table at lines 118-132) to the single-page layout and verify the documented routes match `adminRoutes` exactly

## 2. Anchors, expandable rows, and section index

- [x] 2.1 Add stable anchors (`id="network-<name>"`, `id="host-<id>"`, `id="lighthouse-<id>"`, `id="invite-<id>"`, `id="audit"`, `id="settings"`) with `scroll-margin-top` on anchored elements, and verify the render test asserts the ids exist for networks, hosts, lighthouses, and invites
- [x] 2.2 Add `scroll-behavior: smooth` with a `prefers-reduced-motion` opt-out in `admin.css`, and verify the dark-scheme and small-viewport media rules still apply (existing responsive assertions plus a manual loopback check at narrow width)
- [x] 2.3 Extend `admin.js` with anchor-expansion on load (expand the target `<details>` and scroll it into view) and a scroll-spy section index in the sticky topbar (Overview, per-network links, Audit, Settings), staying within the ~150-line budget, and verify a manual loopback session: deep link `/#host-<id>` expands and scrolls, the index highlights the section in view, and `admin.js` contains no external references
- [x] 2.4 Verify mutation redirects land expanded at the affected object: run a group-change POST in a loopback session and confirm the console reloads at the host's anchor with the row expanded and the reissue confirmation visible

## 3. One-shot invite panel

- [x] 3.1 Render the held invite link in a one-shot panel inside the creating network's invites area (take-once semantics and TTL unchanged) and verify `admin_invites_test.go`: the link renders on the creating load at the invites anchor, a reload of the console shows no link and no retrieval affordance, and the panel warns the link cannot be shown again

## 4. Claim progress poll

- [x] 4.1 Add a guarded same-origin claim-status endpoint returning progress, the actionable rejection message, or the claimed lighthouse id for an in-memory job, and verify a handler test covering progress → completion, rejection, and unknown/expired job after restart semantics (nothing persisted)
- [x] 4.2 Render the in-place claim progress panel in the network section after `POST /lighthouses/claim` and extend `admin.js` with the poll that swaps to the claimed lighthouse's expanded row on completion or the actionable error on rejection, and verify `admin_lighthouses_test.go` asserts the anchored redirect, the panel markup, and that a rejected claim preserves the submitted form state
- [x] 4.3 Remove the claim progress page and meta refresh, and verify no template references `http-equiv="refresh"` and claim state remains memory-only across restarts

## 5. Visual restyle: density, slate dark, Inter

- [x] 5.1 Densify the console spacing (compact card padding, row heights, counts strip) on the existing token architecture, retune the dark-scheme tokens to layered slate (`#0F172A` background, `#1B2336` surfaces, `#272F42` muted fills, `#475569` borders, near-white text, status-green `#22C55E` accents, no glow) replacing the implemented OLED true-black, refresh the light-scheme tokens to cool paper (`#F8FAFC` background, white surfaces, `#E2E8F0` borders, sky-blue `#0369A1` accent) with semantic ok/err/warn/danger re-tuned per scheme, keep the sticky topbar with the section index and the inline SVG chevron for `<details>` rows, and verify both color schemes render with 7:1 body contrast in dark and 4.5:1 in light, and no horizontal scroll at small widths (manual loopback pass; existing CSS-adjacent tests stay green)
- [x] 5.2 Embed Inter as static woff2 weights 400/500/600 via `//go:embed` served from `/assets` behind same-origin `@font-face` rules with the SIL OFL notice shipped alongside and a fallback chain to the system stack, and verify a loopback render with no external references (the "No external references" spec scenario), fonts loading from `/assets`, and fingerprints and addresses still rendering in `ui-monospace`

## 6. Integration checks

- [x] 6.1 `make vet` and `go test ./... -count=1` pass
- [x] 6.2 `scripts/smoke.sh` passes end to end (provider serves the single-page console without regression to CLI-driven provisioning)
