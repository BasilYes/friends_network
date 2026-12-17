# provider-admin-ui Specification

## Purpose

Defines the provider's browser console: how it orients an administrator, how it organizes networks, hosts, lighthouses, invites, audit, and identity, and which administrator operations can be completed without the CLI.

## Requirements

### Requirement: Single-page console presentation

The authenticated console SHALL present every administrator-visible state and operation on a single page: each network with its CAs, lighthouses, hosts, and invites, plus audit and provider settings, reachable by scrolling without console page navigation. Object detail SHALL be revealed by expanding the object's row in place. The console SHALL keep a section index visible that indicates the section currently in view.

#### Scenario: All state without navigation

- **WHEN** an authenticated administrator opens the console
- **THEN** every network with its CAs, lighthouses, hosts, and invites, plus the audit and settings areas, is present in one document, and no console link navigates to another console page

#### Scenario: Deep link opens an object

- **WHEN** the console is opened at an object's in-page anchor
- **THEN** the object's row is expanded and scrolled into view

#### Scenario: Mutation lands in place

- **WHEN** a console mutation succeeds
- **THEN** the console reloads positioned at an anchor near the affected object with the outcome message visible there

#### Scenario: Current section is indicated

- **WHEN** the administrator scrolls to a section of the page
- **THEN** the visible section index indicates that section as current

### Requirement: Guided overview

The console SHALL summarize network, host, lighthouse, certificate-expiry, and session state at the top of the console page and SHALL state the next provisioning step implied by the current state.

#### Scenario: Fresh provider is guided to network creation

- **WHEN** an administrator signs in and no network exists
- **THEN** the overview prompts the administrator to create a network

#### Scenario: Network without a lighthouse is blocked visibly

- **WHEN** a network exists but has no registered lighthouse
- **THEN** the overview prompts the administrator to claim a lighthouse and states that invites are unavailable until one is claimed

#### Scenario: Network ready for an invite

- **WHEN** a network has a registered lighthouse and no usable invite
- **THEN** the overview prompts the administrator to create an invite

#### Scenario: Enrolled hosts replace the next step

- **WHEN** hosts are enrolled
- **THEN** the overview shows host inventory counts with stale and expiring indicators

### Requirement: Object anchors and expandable rows

Each network, host, lighthouse, and invite SHALL be reachable at a stable in-page anchor on the console page, and expanding an object's row SHALL reveal its detail without leaving the page. A network's section SHALL list that network's hosts, CAs, lighthouses, and invites.

#### Scenario: Network detail lists owned objects

- **WHEN** an administrator scrolls to a network's section
- **THEN** the section shows the network's prefixes, groups, revision, CAs with fingerprints and validity, lighthouses, hosts, and invites

#### Scenario: Collection pages link to detail pages

- **WHEN** an administrator activates a host or lighthouse row's anchor or expander
- **THEN** that object's detail is revealed on the same page without console page navigation

### Requirement: Network selection without free text

Every console operation scoped to a network SHALL offer the existing networks as choices; the console MUST NOT require an administrator to type a network name.

#### Scenario: Invite listing across networks

- **WHEN** an administrator views the invites area of a network's section
- **THEN** only that network's invites are listed, and every network's invites are visible by scrolling the console page

#### Scenario: Scoped forms use the existing network set

- **WHEN** an administrator creates an invite, claims a lighthouse, or manages a CA
- **THEN** the network is selected from the existing networks

### Requirement: One-shot invite presentation

After an invite is created, the console SHALL present its link in a one-shot panel on the page load that created it, with a warning that the link cannot be shown again. Invite listings MUST NOT imply that a link can be retrieved later.

#### Scenario: Link is presented once

- **WHEN** an invite is created
- **THEN** the one-shot panel shows the full link, copy affordance, and expiry, and warns that it will not be shown again

#### Scenario: Later invite views omit the link

- **WHEN** the administrator revisits the invite listing or reloads the console
- **THEN** only invite identity, expiry, proposed name, groups, and status are shown

### Requirement: Asynchronous lighthouse claim

The console SHALL start a lighthouse claim without blocking the browser request and SHALL report progress, the actionable rejection message, and the claimed lighthouse's row on the console page. Claim progress state MUST NOT be persisted across provider restarts.

#### Scenario: Successful claim

- **WHEN** the administrator submits a valid claim link for a network
- **THEN** the console shows claim progress in place and then the claimed lighthouse's row with its transfer endpoint, underlay address, and status

#### Scenario: Rejected claim keeps the form usable

- **WHEN** the lighthouse rejects the claim or cannot be reached
- **THEN** the console shows the actionable error and preserves the submitted network and link

#### Scenario: Interrupted claim leaves no partial record

- **WHEN** the provider restarts while a claim is in progress
- **THEN** the in-progress claim is no longer shown and lighthouse listings reflect only stored registrations

### Requirement: Host lifecycle visibility

Host views SHALL show active, stale, or revoked status, certificate expiry with a warning when near, last-seen time, applied revision, groups, overlay addresses, and the transfer endpoint. A group change SHALL state that the host certificate is reissued.

#### Scenario: Stale host is visible

- **WHEN** a host has not been observed within the configured staleness window
- **THEN** its row and expanded detail show a stale status distinct from revoked

#### Scenario: Group change announces reissue

- **WHEN** an administrator changes a host's groups
- **THEN** the console confirms that the certificate was reissued and shows the new expiry

### Requirement: CA lifecycle visibility

Each network's section SHALL show every CA with its fingerprint, validity, and status, and SHALL distinguish the active CA from a predecessor. A refused retirement SHALL show the reason, including the hosts that still depend on the predecessor.

#### Scenario: Rotation announces the trust bundle

- **WHEN** an administrator rotates a network CA
- **THEN** the console reports the successor fingerprint and that the trust bundle now contains both CAs

#### Scenario: Retirement refusal names dependents

- **WHEN** retirement is refused because live host certificates depend on the predecessor
- **THEN** the console shows the refusal reason and the dependent hosts

### Requirement: Identity and session management

Provider settings SHALL show the control-plane fingerprint, allow identity rotation behind a typed confirmation that names its consequences, and SHALL list active administrator sessions with the ability to revoke them.

#### Scenario: Rotation names consequences

- **WHEN** the administrator requests identity rotation
- **THEN** the console requires a typed confirmation and states that unused invites are invalidated and lighthouses must be re-claimed

#### Scenario: Sessions are listed and revocable

- **WHEN** the administrator views provider settings
- **THEN** active sessions show creation and expiry time and can be revoked, and revoking the current session signs it out

### Requirement: Audit filtering

The audit view SHALL show time, actor, action, target, and details for retained entries and SHALL allow filtering by action and actor.

#### Scenario: Filtering narrows the retained window

- **WHEN** the administrator filters by action or actor
- **THEN** only matching entries within the retained window are shown and the active filters are visible

### Requirement: Destructive operation confirmation

The console SHALL require explicit confirmation for host, invite, and lighthouse revocation and for network deletion, and SHALL require typed confirmation for network deletion and control-plane identity rotation.

#### Scenario: Unconfirmed revocation does not mutate

- **WHEN** a revocation request arrives without the confirmation step
- **THEN** no state change occurs

#### Scenario: Typed confirmation is required

- **WHEN** the administrator deletes a network or rotates the control-plane identity
- **THEN** the request only proceeds after the administrator types the required confirmation value

### Requirement: Centered sign-in presentation

The sign-in screen SHALL center its sign-in card horizontally and vertically within the viewport and SHALL remain usable on small viewports.

#### Scenario: Sign-in card centered

- **WHEN** an unauthenticated administrator opens the sign-in page
- **THEN** the sign-in card is centered horizontally and vertically in the viewport

#### Scenario: Small viewports remain usable

- **WHEN** the sign-in page is opened on a narrow or short viewport
- **THEN** the sign-in card stays within the viewport without horizontal scrolling and the form fields remain usable

### Requirement: Theme control

The authenticated console SHALL provide a single theme control in its topbar that cycles through system, light, and dark states. The default state SHALL follow the system/browser color-scheme preference. An explicit light or dark selection SHALL persist across console page loads until the administrator changes it. The sign-in and not-found pages MUST NOT present the theme control.

#### Scenario: Default follows system preference

- **WHEN** an administrator opens the console without having selected a theme
- **THEN** the console renders according to the browser/OS color-scheme preference and the control reports the system state

#### Scenario: Explicit selection persists

- **WHEN** the administrator selects light or dark with the theme control
- **THEN** the console renders that theme immediately and continues to render it on subsequent console loads

#### Scenario: System preference changes while following system

- **WHEN** the administrator has not selected an explicit theme and the browser/OS color-scheme preference changes
- **THEN** the console updates to the new system preference

#### Scenario: Control cycles states

- **WHEN** the administrator activates the theme control
- **THEN** it advances in the order system, light, dark, system and exposes its current state and next action accessibly

#### Scenario: Control is absent outside the console

- **WHEN** an administrator views the sign-in or not-found page
- **THEN** no theme control is present

### Requirement: Self-contained presentation

The console SHALL serve every template, stylesheet, and script from the provider itself, MUST NOT reference external origins, and SHALL render without internet access. It SHALL adapt to small viewports and to the system color scheme preference, and SHALL honor an explicitly selected light or dark theme.

#### Scenario: Offline provider renders fully

- **WHEN** the provider has no internet access
- **THEN** every console page renders with its styles and scripts in both the system and explicitly selected themes

#### Scenario: No external references

- **WHEN** any console page is served
- **THEN** its markup contains no reference to an external origin

### Requirement: Scheme- and host-independent console URLs

The console SHALL emit relative navigation, form action, redirect, and asset URLs and MUST NOT embed an absolute scheme or host, so the same pages work over provider TLS, an HTTPS reverse proxy, or local plain HTTP.

#### Scenario: Console works behind an HTTPS public URL

- **WHEN** the console renders for a request fronted by an HTTPS reverse proxy
- **THEN** its form actions, links, and embedded asset references are relative and contain no absolute console URL

#### Scenario: Redirects stay relative

- **WHEN** a console mutation redirects to the console page or sign-in page
- **THEN** the redirect Location is a relative path rather than an absolute scheme and host
