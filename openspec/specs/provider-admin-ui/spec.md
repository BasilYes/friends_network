# provider-admin-ui Specification

## Purpose

Defines the provider's loopback browser console: how it orients an administrator, how it organizes networks, hosts, lighthouses, invites, audit, and identity, and which administrator operations can be completed without the CLI.

## Requirements

### Requirement: Guided overview

The console SHALL summarize network, host, lighthouse, certificate-expiry, and session state on one page and SHALL state the next provisioning step implied by the current state.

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

### Requirement: Object pages

Each network, host, and lighthouse SHALL be reachable at a stable page path, and each collection page SHALL link to its objects' pages. A network page SHALL list that network's hosts, CAs, lighthouses, and invites.

#### Scenario: Network detail lists owned objects

- **WHEN** an administrator opens a network page
- **THEN** the page shows the network's prefixes, groups, revision, CAs with fingerprints and validity, lighthouses, hosts, and invites

#### Scenario: Collection pages link to detail pages

- **WHEN** an administrator views the host or lighthouse collection
- **THEN** every row links to that object's page

### Requirement: Network selection without free text

Every console operation scoped to a network SHALL offer the existing networks as choices; the console MUST NOT require an administrator to type a network name.

#### Scenario: Invite listing across networks

- **WHEN** an administrator opens the invites view
- **THEN** invites from all networks are listed and a network filter is offered

#### Scenario: Scoped forms use the existing network set

- **WHEN** an administrator creates an invite, claims a lighthouse, or manages a CA
- **THEN** the network is selected from the existing networks

### Requirement: One-shot invite presentation

After an invite is created, the console SHALL present its link on a dedicated confirmation view with a warning that the link cannot be shown again. Invite listings MUST NOT imply that a link can be retrieved later.

#### Scenario: Link is presented once

- **WHEN** an invite is created
- **THEN** the confirmation view shows the full link, copy affordance, and expiry, and warns that it will not be shown again

#### Scenario: Later invite views omit the link

- **WHEN** the administrator revisits the invite listing or refreshes the confirmation view
- **THEN** only invite identity, expiry, proposed name, groups, and status are shown

### Requirement: Asynchronous lighthouse claim

The console SHALL start a lighthouse claim without blocking the browser request and SHALL report progress, the actionable rejection message, and the claimed lighthouse page. Claim progress state MUST NOT be persisted across provider restarts.

#### Scenario: Successful claim

- **WHEN** the administrator submits a valid claim link for a network
- **THEN** the console shows claim progress and then the new lighthouse page with its transfer endpoint, underlay address, and status

#### Scenario: Rejected claim keeps the form usable

- **WHEN** the lighthouse rejects the claim or cannot be reached
- **THEN** the console shows the actionable error and preserves the submitted network and link

#### Scenario: Interrupted claim leaves no partial record

- **WHEN** the provider restarts while a claim is in progress
- **THEN** the progress page no longer exists and lighthouse listings reflect only stored registrations

### Requirement: Host lifecycle visibility

Host views SHALL show active, stale, or revoked status, certificate expiry with a warning when near, last-seen time, applied revision, groups, overlay addresses, and the transfer endpoint. A group change SHALL state that the host certificate is reissued.

#### Scenario: Stale host is visible

- **WHEN** a host has not been observed within the configured staleness window
- **THEN** its row and page show a stale status distinct from revoked

#### Scenario: Group change announces reissue

- **WHEN** an administrator changes a host's groups
- **THEN** the console confirms that the certificate was reissued and shows the new expiry

### Requirement: CA lifecycle visibility

The network page SHALL show every CA with its fingerprint, validity, and status, and SHALL distinguish the active CA from a predecessor. A refused retirement SHALL show the reason, including the hosts that still depend on the predecessor.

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

### Requirement: Self-contained presentation

The console SHALL serve every template, stylesheet, and script from the provider itself, MUST NOT reference external origins, and SHALL render without internet access. It SHALL adapt to small viewports and to a dark color scheme preference.

#### Scenario: Offline provider renders fully

- **WHEN** the provider has no internet access
- **THEN** every console page renders with its styles and scripts

#### Scenario: No external references

- **WHEN** any console page is served
- **THEN** its markup contains no reference to an external origin
