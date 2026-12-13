# Tasks

## 1. Embedded assets, layout, and docs skeleton

- [ ] 1.1 Create `internal/provider/admin/` with `layout.html`, `admin.css`, `admin.js`, and one page template per console view; load the directory with `go:embed` and parse each page through the shared layout. Verify `go build ./...` succeeds and a package test asserts every embedded page name resolves.
- [ ] 1.2 Implement buffered rendering so template errors return a 500 without a partial page, and add a test that injects a broken template and asserts an error status with no partial body.
- [ ] 1.3 Add the shared layout: provider name, control-plane fingerprint chip, navigation (Overview, Networks, Hosts, Lighthouses, Invites, Audit, Settings), flash region, and sign-out. Verify a layout render test asserts each navigation target is present and that no rendered page references an external origin.
- [ ] 1.4 Add the stylesheet and dark-scheme/small-viewport rules, and move every inline style off existing pages. Verify a test scans rendered HTML for `style=` and `http://`/`https://` references and fails on both.
- [ ] 1.5 Add the "Admin UI" section to `docs/provider.md` with the console route map and loopback/offline note, and verify `go test ./docs` passes.

## 2. Routing and request plumbing

- [ ] 2.1 Replace the flat mux registration with the route table from `design.md`, using method-and-wildcard `ServeMux` patterns plus a static `/assets/` handler. Verify a routing test enumerates every route and asserts 200/303/404 as appropriate.
- [ ] 2.2 Add shared helpers for path values, form parsing, and redirects, keeping the existing `message=`/`error=` flash contract. Verify flash messages survive a redirect and render inside the layout.
- [ ] 2.3 Keep login, logout, and session middleware working on the new mux. Verify the existing login, wrong-code, rate-limit, and logout tests pass unchanged in behavior.

## 3. Overview and networks

- [ ] 3.1 Implement the overview derivation (create network, claim lighthouse, create invite, or inventory) with counts and expiring/stale badges. Verify table-driven tests cover each state transition, including a network with a lighthouse and no invite.
- [ ] 3.2 Implement `/networks` list and create, replacing free-text network input with explicit forms. Verify create validation errors render without redirect loops and a successful create appears in the list.
- [ ] 3.3 Implement `/networks/{name}` detail with prefixes, groups, revision, hosts, CAs, lighthouses, and invites sections, and a not-found page for unknown names. Verify the detail test asserts each section and the unknown-name test asserts 404.
- [ ] 3.4 Implement network deletion with typed confirmation and surface the backend refusal naming active hosts. Verify tests cover wrong typed value, refusal, and success.

## 4. CA lifecycle

- [ ] 4.1 Render every CA on the network page with fingerprint, validity, and status, distinguishing the active CA from a predecessor. Verify a two-CA fixture renders both with labels.
- [ ] 4.2 Implement rotate and retire actions with success messages naming the successor fingerprint and trust bundle. Verify tests assert the rotate message and that retire refusal renders the dependent host names.

## 5. Lighthouses and asynchronous claim

- [ ] 5.1 Implement the claim job store on `Server` (create, get, complete, expire, one pending job per network) with a mutex and a ten-minute sweep. Verify unit tests cover pending, terminal removal, expiry, and duplicate submission for one network.
- [ ] 5.2 Implement `POST /lighthouses/claim` to validate the network and link, start `ClaimLighthouse` in a detached-context goroutine with a deadline, and redirect to the progress page. Verify a test with a stubbed claim function asserts the job becomes done and the redirect target.
- [ ] 5.3 Implement `/lighthouses/claim/{job}` with meta-refresh pending, actionable failure preserving submitted values, and redirect to the lighthouse page on success. Verify tests cover pending, failure, success, and unknown job.
- [ ] 5.4 Implement `/lighthouses` and `/lighthouses/{id}` with transfer endpoint, underlay address, status, and revocation. Verify listing links to detail and that revoke requires confirmation.
- [ ] 5.5 Document claim recovery in `docs/provider.md` (restart mid-claim, single-use code, check with `fnd lighthouse ls`) and verify `go test ./docs`.

## 6. Hosts

- [ ] 6.1 Implement `/hosts` with active/stale/revoked status, expiry warning, last-seen, applied revision, and a network filter, using `HostStatuses`. Verify stale and revoked rows are distinguishable and filter narrows results.
- [ ] 6.2 Implement `/hosts/{id}` with certificate fingerprint, addresses, groups, revision, endpoint, and the groups editor. Verify a groups change confirms reissue and shows the new expiry.
- [ ] 6.3 Implement host revocation behind confirmation and render the blocklist consequence. Verify the unconfirmed request does not mutate and the confirmed one does.

## 7. Invites

- [ ] 7.1 Add `ListAllInvites` to the store and cover it with a store test that lists invites across two networks.
- [ ] 7.2 Implement `/invites` with a network filter and status columns, and invite creation scoped to a selected network. Verify the previously broken empty-network listing case returns a page, not an error redirect.
- [ ] 7.3 Implement the one-shot `/invites/{id}` confirmation view with copy affordance and the "cannot be shown again" warning, redirecting there after creation. Verify refresh or direct revisit shows the unavailable notice without the link.
- [ ] 7.4 Implement invite revocation behind confirmation and document the one-shot link behavior in `docs/provider.md`. Verify tests cover revoke and `go test ./docs` passes.

## 8. Settings, identity, and sessions

- [ ] 8.1 Add `ListSessions` to the store with a test covering live, expired, and revoked sessions.
- [ ] 8.2 Implement `/settings` showing the control-plane fingerprint and active sessions with creation/expiry time. Verify the fingerprint matches `Identity()` and only live sessions are listed.
- [ ] 8.3 Implement identity rotation behind typed confirmation that names its consequences. Verify the wrong typed value is refused, the success message names the new fingerprint, and unused invites are invalidated.
- [ ] 8.4 Implement session revocation, including revoking the current session, which signs the administrator out. Verify tests cover revoking another session and self-revocation.

## 9. Audit

- [ ] 9.1 Implement `/audit` with action and actor filters over the retained window and visible active filters. Verify tests cover filtered and unfiltered views and that entries outside the window are not shown.

## 10. Request integrity and response hardening

- [ ] 10.1 Implement the session-bound CSRF token (derived from the master key and session ID), render it in every mutating form, and verify it in middleware for non-GET/HEAD requests. Verify tests cover missing token, cross-session token, and valid token.
- [ ] 10.2 Reject state-changing requests whose `Origin` header is present and not the admin origin. Verify a test posts a foreign origin with a valid token and asserts rejection.
- [ ] 10.3 Apply the security-header wrapper to the whole admin mux, including login and static assets. Verify a test asserts the CSP, frame denial, nosniff, and no-referrer headers on a page, a redirect, and an asset.
- [ ] 10.4 Confirm the served policy does not block the console: load every page and asset through the test mux and assert the policy admits same-origin scripts and styles. Verify with `go test ./internal/provider -run TestAdmin`.

## 11. Integration verification

- [ ] 11.1 Run `go test ./... -count=1`, `go vet ./...`, and `scripts/smoke.sh`, and confirm the console renders every page against a freshly initialized provider.
- [ ] 11.2 Walk the full provisioning path in a browser (create network, claim lighthouse, create invite, copy link once, enroll a host, change groups, revoke) and confirm the overview's next step changes at each stage.
- [ ] 11.3 Re-read `docs/provider.md` against the shipped console and verify no documented route or behavior has drifted (`go test ./docs`).

## Workflow follow-up

- Archive the change after review requirements are satisfied.
- Verify the archived capabilities: `provider-admin-ui` exists as a spec and `provider-control-plane` gained the two new requirements.
