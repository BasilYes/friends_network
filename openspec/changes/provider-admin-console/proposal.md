# Proposal

## Why

The provider's loopback admin UI is a single page of flat tables and free-text forms: every object in the system is a row, actions are unlabeled buttons, destructive operations have no confirmation, and the one piece of information that cannot be recovered (an invite link) is shown as a line of text that disappears on refresh. Meanwhile the operations that make a provider useful live only in the `fnd` CLI, so an administrator who is not comfortable in a terminal cannot claim a lighthouse, rotate a CA, change host groups, or inspect the control-plane fingerprint. The result is a UI that is technically complete but incomprehensible, and a CLI that is the real product.

## What Changes

- Replace the single dashboard with an object-oriented console: a shared layout and navigation, an overview with a computed next-step card, and dedicated pages for networks, hosts, lighthouses, invites, audit, and provider settings.
- Give each object a stable home: `/networks/{name}` owns its hosts, CAs, lighthouses, and invites; `/hosts/{id}` shows certificate, addresses, groups, applied revision, last-seen, and staleness; `/lighthouses/{id}` shows transfer endpoint, underlay address, and status.
- Bring the remaining administrator operations into the browser: claim a lighthouse, rotate/retire a CA with successor context, edit host groups, revoke hosts/invites/lighthouses, rotate the control-plane identity, list and revoke active sessions, and filter the audit log.
- Make lighthouse claiming asynchronous in the UI because the claim dials out with a multi-minute timeout: the POST starts a job and redirects to a progress page instead of blocking a form submission.
- Present invite creation as a one-shot moment: a dedicated screen with the link and a warning that it cannot be shown again, since only the token hash is stored.
- Add CSRF protection to every mutating admin request and set restrictive security headers on all admin responses, now that the browser is the primary way to mutate provider state.
- Move the admin templates and stylesheet into an embedded asset directory so the console can grow without 400-line template strings. **BREAKING** for internal template layout only; no wire or CLI behavior changes.

Out of scope, deliberately: first-run setup (`fnd init` still creates admin credentials and TOTP in the terminal), `fnd serve`, `fnd backup`/`fnd restore` (no provider state is downloadable from the browser), any JSON API for the UI, and screenshot documentation.

## Capabilities

### New Capabilities
- `provider-admin-ui`: the loopback browser console's information architecture, guided next-step behavior, per-object pages, browser parity for administrator operations, one-shot invite presentation, asynchronous lighthouse claiming, and audit filtering.

### Modified Capabilities
- `provider-control-plane`: administrator authentication gains requirements for session-bound request tokens on mutating operations and restrictive security headers on administrative responses.

## Impact

- `internal/provider/admin.go`: routes, handlers, and data assembly; templates move out.
- New `internal/provider/admin/` embedded templates and stylesheet (`go:embed`).
- `internal/provider/server.go`: security-header middleware and in-memory claim-job state.
- `internal/provider/store.go`: query for all invites (the current `ListInvites` requires a network name) and a session listing query.
- `internal/provider/admin_test.go`: page-level and CSRF tests, preserving existing assertions.
- `docs/provider.md`: new "Admin UI" section describing the flows.
- No changes to `internal/apiv1`, agent, lighthouse, invite encoding, or the CLI surface.
