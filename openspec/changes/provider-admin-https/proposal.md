# Proposal

## Why

The provider's admin console is hard-coded to plain HTTP on a loopback listener. Operators who reach it from another machine — directly over a LAN/VPN, or through a TLS reverse proxy — have no supported way to protect the admin session and credentials in transit. The provider should serve HTTPS by default with an auto-generated self-signed certificate, allow an explicit opt-out for plain HTTP deployments, and keep the external browser connection on HTTPS.

## What Changes

- **BREAKING**: The provider admin listener serves HTTPS with an auto-generated self-signed certificate by default. A `config.json` without an `admin_tls` key also defaults to HTTPS, so upgrading switches existing providers from `http://` to `https://` and requires accepting the self-signed certificate in browsers.
- Add `admin_tls` (default `true`; explicit `false` serves plain HTTP), `admin_tls_hosts` (optional additional DNS names/IPs for certificate SANs), and `admin_public_url` (optional external `https://` origin when a TLS reverse proxy fronts the provider).
- Generate and store the self-signed admin certificate in the provider database encrypted with the master key, with SANs covering localhost/loopback, the host name, configured names/IPs, and the bind address as applicable. Regenerate it on `fnd serve` when missing, expired, or when the configured SAN set changes, and print its fingerprint at startup.
- Enforce the external-HTTPS boundary: with `admin_tls: false`, a loopback bind remains allowed, while a non-loopback bind is refused unless `admin_public_url` is an `https://` URL (the documented TLS reverse-proxy deployment, including a proxy reached over a VPN). `admin_public_url` itself must always be `https://`.
- Use the effective HTTPS origin for administrative request origin checks, mark session cookies `Secure` when the effective connection is HTTPS (provider TLS or an `https://` public URL), and send HSTS on HTTPS responses.
- Update `fnd init`/`fnd serve` output and documentation for the new listener behavior, configuration, certificate trust/SANs, and reverse-proxy setup; keep the provider free of any device-facing listener.
- Replace the loopback-only admin listener contract in the provider specs and repository docs with the HTTPS-by-default transport rule.

Semantic version bump: **major** (`2.2.0` → `3.0.0`), because upgrading changes the default admin transport and URL for every existing provider.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `provider-control-plane`: administration endpoint initialization and authentication requirements move from loopback-only plain HTTP to HTTPS-by-default with explicit opt-out rules; adds self-signed admin certificate lifecycle, public URL validation, HTTPS-aware origin checks, Secure cookies, and HSTS.
- `provider-admin-ui`: the console is no longer described as loopback-only; its self-contained presentation remains, with the transport supplied by the provider admin listener's HTTPS/public-URL configuration.

## Impact

- `internal/provider/config.go`, `server.go`, `admin_security.go`, `admin.go`, `admin_settings.go`, new admin TLS certificate generation/storage code, and a new provider DB migration; backup/restore includes the stored certificate automatically.
- `internal/provider/*_test.go` and `internal/integration/*` listener/console harnesses, plus Docker e2e health checks and sample provider configs that assume `http://127.0.0.1:8444`.
- `cmd/fnd/main.go` startup/init output and CLI help; `VERSION` to `3.0.0`.
- `docs/units/fnd/*` (`README.md`, `setup.md`, `state.md`, `calls/admin-http.md`, `calls/cli.md`), `docs/shared/project/test-catalog.md`, `docs/user/getting-started.md`, `AGENTS.md`, and Docker deploy configs that health-check the provider admin endpoint.
- No wire-type, `apiv1`, agent, lighthouse, or device-listener changes.
