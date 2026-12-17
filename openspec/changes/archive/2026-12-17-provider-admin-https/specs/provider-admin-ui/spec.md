# Spec Delta

## ADDED Requirements

### Requirement: Scheme- and host-independent console URLs

The console SHALL emit relative navigation, form action, redirect, and asset URLs and MUST NOT embed an absolute scheme or host, so the same pages work over provider TLS, an HTTPS reverse proxy, or local plain HTTP.

#### Scenario: Console works behind an HTTPS public URL

- **WHEN** the console renders for a request fronted by an HTTPS reverse proxy
- **THEN** its form actions, links, and embedded asset references are relative and contain no absolute console URL

#### Scenario: Redirects stay relative

- **WHEN** a console mutation redirects to the console page or sign-in page
- **THEN** the redirect Location is a relative path rather than an absolute scheme and host
