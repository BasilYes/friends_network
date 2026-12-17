# Design

## Context

See `proposal.md` — Why.

The provider currently has one listener: `Server.Run` calls `net.Listen("tcp", AdminAddr)` and `http.Server{Handler: AdminHandler()}` serves plain HTTP (`internal/provider/server.go`). All administrative security assumptions build on that loopback listener:

- `checkOrigin` accepts only `"http://" + r.Host` plus opaque `Origin: null` with same-origin Fetch Metadata (`internal/provider/admin_security.go`).
- Session cookies set `HttpOnly` and `SameSite=Strict`, never `Secure` (`internal/provider/admin.go`, `admin_settings.go`).
- `AdminAddr` is the only admin transport configuration in `config.json`; `PublicName` exists in `Config` but is not used elsewhere.
- Provider private keys are stored as AES-256-GCM envelopes encrypted with the master key in `provider.db` (`internal/pki/envelope.go`); backups ship `provider.db`, `master.key`, and `config.json`.
- Provider migrations currently end at Version 4; `TestProviderMigrationsUpAndDown` exercises every migration up and down.
- Documentation and the `provider-control-plane` spec state that administration is loopback-only, so the contract changes along with the code.

## Goals / Non-Goals

**Goals:**

- HTTPS by default on the provider administration listener with an auto-generated, stored, reusable self-signed certificate.
- Configuration-only mode switching on restart: `admin_tls`, `admin_tls_hosts`, `admin_public_url`.
- Preserve the external-HTTPS boundary: plain HTTP only on loopback, or on a non-loopback interface only when an `https://` public URL identifies a TLS reverse proxy.
- Make origin/CSRF checks, session cookies, and response headers aware of the effective HTTPS origin.
- Keep the provider free of any device-facing listener and keep backup/restore complete.

**Non-Goals:**

- Custom/CA-signed admin certificate files or ACME integration (self-signed only; operators can still terminate TLS at a reverse proxy).
- Changing admin authentication, TOTP, session lifetime, rate limits, console UI, or embedded assets.
- Trusting `X-Forwarded-Proto`, `X-Forwarded-Host`, or arbitrary proxy headers.
- Adding transport prompts or additional flags to `fnd init`; transport changes are made by editing `config.json` and restarting.
- Changing lighthouse admin listeners, agent/lighthouse wire protocols, or `apiv1` types.

## Decisions

### Config model: optional pointer boolean plus transport fields

Add to `Config`:

- `AdminTLS *bool json:"admin_tls,omitempty"` — `nil` or `true` means HTTPS; explicit `false` means plain HTTP. New configs from `DefaultConfig`/`Init` set `true` so the generated file documents the default. Legacy configs with no key load as `true` (`AdminHTTPS()` helper returns `true` unless the pointer is non-nil and `false`).
- `AdminTLSHosts []string json:"admin_tls_hosts,omitempty"` — extra DNS names and IP literals added to certificate SANs.
- `AdminPublicURL string json:"admin_public_url,omitempty"` — external console origin when a TLS reverse proxy fronts the provider.

Why pointer rather than plain bool: a plain `bool` makes an omitted legacy key indistinguishable from explicit `false`, and the requirement is that upgrading turns HTTPS on for existing providers. Alternative rejected: separate `admin_plaintext: true` key (less direct mapping to `admin_tls: false` requested by the operator).

### Transport validation and effective origin in `Server.Run`/preflight

Add a preflight step before opening background work/listener:

1. Parse `admin_addr` host/port and classify loopback: literal loopback IP (`net.ParseIP(...).IsLoopback()`) or host `localhost`. Wildcard/empty host, specific non-loopback addresses, and non-loopback hostnames are non-loopback.
2. Validate `admin_public_url` when set: absolute `https` URL with a host and no query/fragment/non-root path; reject any other scheme. Normalize to `scheme://host` (no trailing slash).
3. If `admin_tls` is disabled and the bind address is non-loopback, require a valid `https://` `admin_public_url`; otherwise return an actionable startup error.
4. Prepare a `tls.Config` with the admin certificate when HTTPS is enabled.

Effective origin for a request: if `admin_public_url` is set use its normalized `https://host`; otherwise use `https` when provider TLS is enabled or `http` when disabled, plus the request `Host`. Do not read proxy headers.

Alternative rejected: inferring scheme/host from `Forwarded`/`X-Forwarded-*`. Header trust from arbitrary loopback processes is weaker than an explicit configured origin; proxy users set `admin_public_url`.

### Self-signed certificate lifecycle and storage

Add migration Version 5 (with working `Down`) adding columns to `providers`:

- `admin_tls_cert_pem TEXT NOT NULL DEFAULT ''`
- `admin_tls_key_enc BLOB`
- `admin_tls_sans_json TEXT NOT NULL DEFAULT '[]'` (normalized desired SANs used to decide regeneration)

Store methods `GetAdminTLSCert`/`SaveAdminTLSCert` read/write these columns on the singleton provider row. The private key is PEM-encoded and encrypted with `pki.Encrypt(master, ...)`/`pki.Decrypt` so a database-only backup cannot use it and `fnd backup`/`restore` includes it automatically.

A provider-only helper (for example `internal/provider/admin_tls.go`) generates an ECDSA P-256 key and self-signed X.509 certificate valid for one year with `ExtKeyUsageServerAuth`, a CN based on `PublicName` or provider name, and SANs computed from:

- always: `localhost`, `127.0.0.1`, `::1`;
- the OS hostname;
- `PublicName` when set;
- the literal bind host when it is a specific name/IP (not empty or wildcard);
- all local interface unicast IP addresses (so common LAN/VPN IP connects match);
- `admin_tls_hosts` entries (DNS names or parsed IPs).

Normalize SANs (lowercase DNS, canonical IP strings, deduplicated, sorted) and compare with stored `admin_tls_sans_json`, certificate validity window, and parseability. On `fnd serve` with HTTPS enabled, decrypt the stored key if present; reuse the certificate when it parses, is not expired, and its stored SAN set equals the computed desired set; otherwise generate and save a new certificate/key, replacing both. Print the certificate SHA-256 fingerprint and SAN summary at startup (and regenerate message when replaced).

Why exact SAN comparison: the requirement is that config SAN changes take effect on restart; including local interface addresses means network changes also regenerate, which is acceptable for a self-signed cert and is documented.

Alternative rejected: storing cert/key as separate files under the provider directory. It would require extending the backup layout and risks file-mode drift; DB storage follows the existing encrypted-key pattern and backup/restore contract.

### Listener and transport hardening

`Server.Run` binds `net.Listen("tcp", AdminAddr)` once. With HTTPS enabled, serve with `http.Server` configured with the loaded `tls.Certificate` and `TLSConfig.MinVersion = tls.VersionTLS12` (using `ServeTLS` with empty file paths or a `tls.NewListener`, ensuring HTTP/2 is available). With HTTPS disabled, use plain `Serve`.

Add a server method for effective HTTPS (`s.effectiveHTTPS()`): true when provider TLS is enabled or `admin_public_url` is an `https://` URL. Then:

- `secureHeaders` adds `Strict-Transport-Security: max-age=31536000` only when effective HTTPS is true; existing CSP/frame/nosniff/referrer headers remain on every response.
- Session cookie creation (`handleLogin`) and cookie clearing (`handleLogout`, session self-revoke) set `Secure: true` when effective HTTPS is true. Theme cookie behavior is unchanged.
- `checkOrigin` compares present `Origin` against the effective console origin as above (case-insensitive scheme/host, normalized); opaque `Origin: null` + `Sec-Fetch-Site: same-origin` handling stays as today; absent `Origin` still proceeds.

`fnd serve` output prints `admin https://<addr> (self-signed, sha256 <fingerprint>)` when TLS is on, and `admin http://<addr>` with a warning when disabled. No absolute URLs are embedded in console pages/templates; existing relative paths and redirect helper remain compatible with a reverse proxy.

### Tests, docs, and compatibility updates

- Add provider unit tests for config default/legacy loading, validation failures, SAN construction, migration up/down, cert generation/regeneration/encryption, TLS handshake, origin against `admin_public_url`, Secure cookies, and HSTS.
- Update existing test harnesses that use plain HTTP (`internal/provider/*_test.go`, `internal/integration/*`) to explicitly disable TLS where the test is not about transport, or use an HTTPS client for transport tests; update Docker e2e health checks/provider configs to `curl -kfsS https://...` or explicit `admin_tls: false` if needed.
- Update provider docs and contract docs for the new config, certificate/SAN/trust instructions, reverse proxy setup (Caddy/nginx examples, `admin_public_url`, cross-VPN non-loopback plaintext + HTTPS public URL), and the new transport rule; update `docs/shared/project/test-catalog.md` CAC-05/related entries and `AGENTS.md` invariant wording.
- `VERSION` moves `2.2.0` → `3.0.0` (major due to default transport/URL change).

## Risks / Trade-offs

- [Upgrading silently changes existing providers from `http://` to `https://` and breaks existing bookmarks/health checks/scripts] → Explicitly marked **BREAKING**, major version bump, update deploy health checks/docs in the same change; operators can set `admin_tls: false` to restore local plaintext.
- [Self-signed cert browser warnings and hostname/SAN mismatch on remote domains] → Print fingerprint and SANs at startup, document browser trust/fingerprint verification, default SANs cover loopback/hostname/local IPs, `admin_tls_hosts` adds fixed names/IPs, and reverse proxy handles public hostname.
- [HSTS could make switching a browser back to plain HTTP awkward] → HSTS is only sent on effective HTTPS; docs explain clearing browser HSTS/using the proxy URL when switching; plain loopback without HTTPS public URL sends no HSTS.
- [Auto SANs change when machine interfaces/hostname change] → Self-signed certificate is regenerated on next restart and new fingerprint printed; users with fixed trust expectations add `admin_tls_hosts` or use a reverse proxy with a stable cert.
- [Plaintext non-loopback requires `admin_public_url`] → Intentionally enforces the external-HTTPS boundary; direct internal clients should use default TLS (or proxy through the configured HTTPS origin). Documented error message tells the operator which setting to add.
- [Encrypted key in DB is only as safe as master key] → Matches existing CA/control-plane key protection; a DB-only backup still cannot use the admin key or the CA keys.
- [Docs/tests drift because many files mention loopback-only HTTP] → Tasks include explicit updates to docs unit pages, test catalog, AGENTS.md, and Docker configs; `make test`/`go test ./docs` catch contract links and examples.

## Migration Plan

1. Deploy binaries and run migrations on first `fnd` command/`fnd serve` (Version 5 adds admin TLS columns with defaults; no data rewrite).
2. Existing configs without `admin_tls` default to HTTPS on next restart; existing providers generate and store a self-signed certificate on first `fnd serve`. Operators accept the new URL/certificate or set `admin_tls: false` (and, if non-loopback, `admin_public_url`) in `config.json` and restart.
3. Rollback to the previous binary: the extra provider columns are ignored; remove them with the migration Down only when no newer binary is running. Backups made before the change restore into the new binary and generate a certificate on first serve; backups after it retain the stored certificate.
