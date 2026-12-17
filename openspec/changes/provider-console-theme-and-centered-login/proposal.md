# Proposal

## Why

The provider console's sign-in card sits at the top-left of the viewport instead of in the center, and administrators cannot override the browser/OS color scheme: the dark palette only activates through `prefers-color-scheme`, so users who prefer the opposite theme must change their system setting. Both are small presentation gaps in an otherwise self-contained admin panel.

## What Changes

- Center the sign-in card horizontally and vertically in the viewport, adapting to mobile browser chrome, without changing the console or not-found page layouts.
- Add a theme control to the authenticated console topbar that cycles through **system → light → dark** states. The initial/default state follows the browser/OS preference as it does today; an explicit light or dark choice persists across page loads. The control is not added to the login or not-found pages.
- Keep the existing light and dark palettes, adding explicit light/dark overrides that win over the system preference once chosen, and store the explicit choice so the first paint matches it without inline scripts or styles.
- Add/update tests for the centered login layout and theme-control wiring/markup.

Semantic version bump: **minor** (new user-facing console capability) — `VERSION` goes `2.1.1` → `2.2.0`.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `provider-admin-ui`: adds a sign-in screen centering requirement and a theme-control requirement, and extends the self-contained presentation requirement to cover user-selectable themes.

## Impact

- `internal/provider/admin/login.html`, `layout.html`, `admin.css`, `admin.js`
- `internal/provider/admin.go` (layout theme value/cookie read if rendered server-side)
- `internal/provider/admin_pages_test.go` and related console tests
- No API, wire-type, database, or documentation contract changes; no new dependency or external origin.
