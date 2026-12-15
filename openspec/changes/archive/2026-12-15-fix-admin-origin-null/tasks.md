# Tasks

## 1. Fix the origin guard

- [x] 1.1 Update the admin origin check in `internal/provider/admin_security.go` so `Origin: null` proceeds only when `Sec-Fetch-Site` is `same-origin`, is rejected when `Sec-Fetch-Site` is missing or names another value, and absent or concrete origins keep their current behavior; verify with the unit cases added in 1.2.
- [x] 1.2 Extend `internal/provider/admin_security_test.go` to cover `Origin: null` with `Sec-Fetch-Site: same-origin` (login succeeds with a session cookie and a mutation succeeds), `Origin: null` with missing, `same-site`, `cross-site`, and `none` metadata (403, no state change), and repair the skipped absent-origin subtest to actually run; verify `go test ./internal/provider -run 'TestAdminOriginCheck|TestAdminLogin' -count=1` passes.
- [x] 1.3 Make the real HTTP console walk in `internal/integration/console_walk_test.go` send browser-like `Origin: null` and `Sec-Fetch-Site: same-origin` headers on sign-in and at least one mutation; verify `go test ./internal/integration -run TestConsoleProvisioningWalk -count=1` passes.
- [x] 1.4 Document in `docs/units/fnd/calls/admin-http.md` that the no-referrer policy makes browsers send an opaque `Origin: null` on form POSTs and that it is accepted only with same-origin Fetch Metadata; verify `go test ./docs -count=1` passes.
- [x] 1.5 Bump the root `VERSION` from `1.0.0` to `1.0.1`; verify `go test ./internal/version -count=1` passes.

## 2. Verification

- [x] 2.1 Run `make test` and `make vet`; verify every package, including docs and integration checks, passes.

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived result.
