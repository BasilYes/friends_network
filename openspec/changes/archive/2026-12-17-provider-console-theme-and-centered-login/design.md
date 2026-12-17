# Design

## Context

See `proposal.md` - Why. The provider console is server-rendered from `internal/provider/admin/*.html`, shares `layout.html` across `login`, `console`, and `notfound`, and serves `admin.css`/`admin.js` same-origin. Its CSP forbids inline styles and inline scripts, and `admin_pages_test.go` asserts that rendered pages contain no `style=`, no `<script>`, and no external origins.

`admin.css` currently defines the light palette in `:root` and the dark palette in `@media (prefers-color-scheme: dark) { :root { ... } }`. The sign-in page renders `.card.card-narrow` as the first child of the shared `<main class="container">`, which left-aligns it at the top.

## Goals / Non-Goals

**Goals:**

- Center the sign-in card horizontally and vertically in a way that stays reachable on short viewports and uses `dvh` units where supported.
- Add a console-only topbar theme control that cycles `system -> light -> dark` with system as the default and persisted explicit choices.
- Apply the stored explicit theme on first paint without inline scripts or styles.

**Non-Goals:**

- Adding the theme control to the login or not-found pages.
- Redesigning the palettes, typography, layout of the console, or adding new external assets.
- Changing session/auth cookies or any server-side state model.

## Decisions

**Use a cookie for the explicit theme and render `data-theme` on `<html>`.**

- `basePage` reads a small non-sensitive cookie (for example `friendsnet_theme`) and accepts only the exact values `light` and `dark`; missing, empty, or any other value maps to the system state and renders no `data-theme` attribute.
- `layout.html` emits `data-theme="light"` or `data-theme="dark"` on the `<html>` element when an explicit value exists. The server also exposes the initial state (`system`/`light`/`dark`) to the layout so the theme control's initial accessible name/icon matches without a client-side flicker.
- The explicit preference is honored by every console page that renders through the shared layout, including sign-in and not-found, so the UI does not jump themes between pages. The theme control itself is emitted only when a console-page-only flag (for example `ThemeControl bool` set by the console handler) is true; it must not be gated on `.Nav`, because the not-found page renders the shared topbar with `Nav` true.
- `admin.js` cycles the state on click, updates `document.documentElement.dataset.theme`, and writes/removes the cookie (`Path=/`, `SameSite=Lax`, long `Max-Age`; not `HttpOnly` because JS must update it, and it holds no secrets).
- _Alternative considered_: `localStorage` applied by `admin.js` at the end of `<body>`. Simpler on the Go side, but an explicit theme could flash the system theme on every reload before the script runs. _Alternative considered_: inline `<head>` snippet for early application; rejected because the CSP and tests forbid inline scripts.

**Make system-following the absence of an explicit theme, using CSS media queries.**

- Keep the light palette as the `:root` default.
- Change the existing dark media block selector to `:root:not([data-theme="light"])` so the system dark palette applies only when the user has not chosen light.
- Add an explicit dark block for `html[data-theme="dark"]` with the same dark tokens, and an explicit light case naturally falls back to the `:root` light tokens because the dark media block excludes it.
- Because system-following is CSS-driven, a live OS/browser color-scheme change updates the console without JS; no `matchMedia` listener is required for correctness.
- _Trade-off_: the dark token block appears twice (media condition and explicit selector) and must stay in sync. Keep the blocks adjacent with a comment matching the existing palette documentation style.
- `color-scheme` is set alongside the tokens so native form controls follow the selected theme.

**Center only the login screen through an explicit layout variant.**

- Add a field to `pageBase` (for example `Centered bool`) set only by the sign-in page; `layout.html` applies a `container-centered` class to `<main>` only when set. The console and not-found pages keep the existing column flow.
- `.container-centered` uses a viewport-height minimum with the `dvh` unit plus a `vh` fallback, flex column layout, and centering that does not clip content on short viewports (auto margins on the card so it scrolls from the top when taller than the viewport). The card fills up to `26rem` on narrow screens and keeps its current padding.
- _Alternative considered_: styling `.card-narrow` globally or using `:has()` from the layout without server data. Generic selectors would also affect the not-found card or rely on newer CSS; the explicit variant is small and unambiguous.

**Place the theme control in the topbar action area.**

- Wrap the theme button and sign-out form in a right-aligned topbar actions container so the button sits beside Sign out without fighting the existing `.signout { margin-left: auto }` rule; adjust the small-viewport rule so both remain reachable.
- The button is a native `<button type="button">` (not a form submission; theme changes need no server mutation or CSRF token). It contains three inline, `aria-hidden` SVG icons (system, sun, moon) already available in the template style of the console and shows only the icon matching the current state; JS updates the state attribute, `aria-label`, and `title` to name the current state and the next action (for example "Theme: system; switch to light"). This satisfies the accessible-name requirement for icon-only controls.
- Style with existing tokens (`--text`, `--bg`, `--line`) and the global `:focus-visible` outline, with a touch target of at least 44px so it meets the console's accessibility expectations and remains within the existing topbar height budget (`scroll-margin-top: 4rem` stays valid).

## Risks / Trade-offs

- **Duplicate dark palette blocks drift** -> Keep both blocks adjacent, update the explanatory comment, and review both when a token changes.
- **Stored cookie renders the `data-theme` attribute for every page, but the control only exists in the console** -> The attribute is harmless on login/not-found and keeps the chosen theme consistent across page transitions; tests assert the control markup is absent on sign-in and not-found pages.
- **JS disabled** -> The theme button has no effect, but the default system theme and all content remain usable; the console already relies on JS for other interactions.
- **Cookie value tampering** -> Server-side decoding accepts only `light`/`dark` and treats anything else as system; the value affects only CSS selectors and is not a security boundary.
- **Short viewports** -> Centering must keep the sign-in form scrollable and never clip the top; using auto margins rather than pure `justify-content: center` on an overflowed flex item avoids unreachable content.

## Migration Plan

No data or API migration. Deploying the updated binary changes only embedded console assets/templates and the additive theme cookie; rolling back reverts the UI. Existing sessions and providers are unaffected.
