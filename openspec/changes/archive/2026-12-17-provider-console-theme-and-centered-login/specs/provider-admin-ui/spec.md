# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

### Requirement: Self-contained presentation

The console SHALL serve every template, stylesheet, and script from the provider itself, MUST NOT reference external origins, and SHALL render without internet access. It SHALL adapt to small viewports and to the system color scheme preference, and SHALL honor an explicitly selected light or dark theme.

#### Scenario: Offline provider renders fully

- **WHEN** the provider has no internet access
- **THEN** every console page renders with its styles and scripts in both the system and explicitly selected themes

#### Scenario: No external references

- **WHEN** any console page is served
- **THEN** its markup contains no reference to an external origin
