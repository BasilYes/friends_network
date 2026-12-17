# Tasks

## 1. Centered sign-in layout

- [x] 1.1 Add a centered layout variant: add a `pageBase` flag set only by the sign-in page, apply a centered class to the shared `<main>` element in `layout.html` when set, and verify the login render carries it while console and not-found renders do not (covered by the test in 1.3).
- [x] 1.2 Style the centered container in `internal/provider/admin/admin.css` with `min-height: 100vh` and a `100dvh` override, horizontal/vertical centering, and auto-margin/short-viewport handling so the card fills up to 26rem and is not clipped; verify the CSS rules are present and load via `go test ./internal/provider -run TestAdminSecurityHeadersEverywhere`.
- [x] 1.3 Extend `internal/provider/admin_pages_test.go` to assert the centered class is applied only on the sign-in page and that the CSS carries the centering rules; verify with `go test ./internal/provider -count=1`.

## 2. Theme persistence and server rendering

- [x] 2.1 Add the theme cookie name and validated read in `basePage` (only `light`/`dark`; absent or any other value is the system state), plus layout fields for the explicit theme, initial state, and a console-only theme-control flag; verify with `go test ./internal/provider -run TestAdminPages` (full assertions added in 2.4).
- [x] 2.2 Emit `data-theme` on `<html>` when an explicit theme cookie is valid, and render the console-only topbar theme control (accessible label/title naming current state and next action, three `aria-hidden` state icons, current state exposed, native `type="button"`) gated by the console flag rather than `.Nav`; verify rendered markup via the tests in 2.4.
- [x] 2.3 Update `admin.css` so the system dark media query applies only when `data-theme` is not `light`, add explicit `html[data-theme="dark"]`/light handling and matching `color-scheme`, and style the topbar action group and theme button with existing tokens, a 44px touch target, and existing focus/hover conventions; verify the CSS selectors and markers via tests in 2.4.
- [x] 2.4 Extend `internal/provider/admin_pages_test.go` to cover theme cookie validation and `data-theme` rendering, presence of the theme control on the console only, absence on sign-in and not-found pages, the theme CSS selectors, and the existing no-inline-styles/external-origin constraints; verify with `go test ./internal/provider -count=1`.

## 3. Three-state theme toggle behavior

- [x] 3.1 Implement the theme cycle in `internal/provider/admin/admin.js`: initialize from the server-rendered state, advance `system -> light -> dark -> system`, update `<html data-theme>`, write/remove the theme cookie, and update the button's `aria-label`, `title`, and visible state icon; verify the script carries the wiring and has no external references via `go test ./internal/provider -run TestAdminScript -count=1`.
- [x] 3.2 Add script-wiring assertions for the three-state cycle and cookie persistence to `TestAdminScriptWiresConsoleBehaviors` (or an adjacent script test); verify with `go test ./internal/provider -count=1`.

## 4. Version and final verification

- [x] 4.1 Update the root `VERSION` file from `2.1.1` to `2.2.0` (minor: new console capability) and verify the version format test passes via `make test` or the relevant package test.
- [x] 4.2 Run `make test` and `make vet` and verify both exit successfully with no failures.

## Workflow follow-up

- Archive the change after verification passes and the administrator confirms.
