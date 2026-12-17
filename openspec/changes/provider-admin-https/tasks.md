# Tasks

## 1. Admin transport configuration and validation

- [ ] 1.1 Extend `internal/provider/config.go` with `AdminTLS *bool` (`admin_tls`), `AdminTLSHosts []string` (`admin_tls_hosts`), and `AdminPublicURL string` (`admin_public_url`), add an `AdminHTTPS()` helper where `nil`/`true` means HTTPS and explicit `false` means plain HTTP, make `DefaultConfig`/`Init` write `admin_tls: true`, and keep legacy configs without the key on HTTPS; verify with config tests covering default, legacy missing key, explicit false, and saved JSON.
- [ ] 1.2 Add transport validation in the provider package: classify loopback from `admin_addr`, validate `admin_public_url` as an absolute `https://host` URL with no query/fragment/non-root path (normalized), and reject `admin_tls: false` with a non-loopback bind unless a valid `admin_public_url` is set; verify unit tests for loopback IPv4/IPv6/`localhost`, wildcard/non-loopback rejection, valid HTTPS proxy acceptance, and `http://` public URL rejection.

## 2. Self-signed admin certificate storage and lifecycle

- [ ] 2.1 Add provider migration Version 5 (with working `Down`) adding `admin_tls_cert_pem`, `admin_tls_key_enc`, and `admin_tls_sans_json` to `providers`, plus store methods to read and save the singleton admin TLS certificate record; verify `TestProviderMigrationsUpAndDown` and store round-trip tests pass.
- [ ] 2.2 Implement the provider admin certificate helper: ECDSA P-256 key, self-signed X.509 server certificate (one-year validity, CN from `PublicName`/provider name, ServerAuth EKU), normalized SANs from loopback names, hostname, `PublicName`, literal bind host, local interface IPs, and `admin_tls_hosts`; encrypt the private key with `pki.Encrypt` and derive/compare the stored SAN set, expiry, and SHA-256 fingerprint. Verify with tests for SAN coverage (auto and explicit DNS/IP), encrypted-key round trip and wrong-master failure, parseable PEM, and fingerprint stability.
- [ ] 2.3 Wire certificate preparation into `Server.Run` before starting listeners/background work: when HTTPS is enabled, decrypt/reuse the stored cert if valid and SANs match, otherwise generate/save/new cert, and print the fingerprint and SAN summary; verify tests for first-start generation, reuse across restarts, regeneration on SAN change/expiry/missing cert, and backup/restore preserving the certificate.

## 3. Listener, effective origin, cookies, and headers

- [ ] 3.1 Update `internal/provider/server.go` to bind the configured admin listener once and serve HTTPS with the prepared certificate (TLS 1.2 minimum) or plain HTTP only when validation permits, failing startup with the actionable validation error before opening the listener; verify with tests that HTTPS handshake succeeds by default, explicit opt-out serves HTTP on loopback, and non-loopback plaintext without public URL fails startup.
- [ ] 3.2 Add effective-origin/effective-HTTPS helpers (configured `admin_public_url`, otherwise `https` for provider TLS or `http` otherwise plus request `Host`) and use them in `admin_security.go`/`admin.go`/`admin_settings.go`: accept matching effective origins (including an `https://` proxy origin), add HSTS on effective HTTPS in `secureHeaders`, mark session cookies `Secure` on login and clearing when effective HTTPS, and leave loopback plaintext without HSTS/Secure. Verify unit tests for foreign origin rejection, direct HTTPS and HTTPS proxy origins passing, opaque-origin behavior unchanged, HSTS and cookie `Secure` flags in all three transport cases, and relative console URLs/redirects.
- [ ] 3.3 Add an end-to-end admin transport test in `internal/integration` exercising a configured HTTPS provider listener with a test client (and separately an HTTP loopback provider with `admin_public_url` for proxy origin/cookie behavior); verify the relevant integration package tests pass.

## 4. CLI, deploy configs, and existing harnesses

- [ ] 4.1 Update `cmd/fnd/main.go` serve output to print `https://` with self-signed fingerprint when TLS is enabled and `http://` with a plaintext warning when disabled; adjust `--admin-addr` help/usage wording so it no longer claims loopback-only, and verify `cmd/fnd` tests and help output expectations pass.
- [ ] 4.2 Update existing provider/integration test harnesses that assume plain HTTP to explicitly configure `admin_tls: false` where TLS is not under test (or use an HTTPS client where appropriate), and update Docker e2e/nebula health checks and provider config generation/scripts to `curl -kfsS https://127.0.0.1:8444/login` or explicit config matching the intended e2e transport; verify `go test ./...` passes and `rg 'http://127\\.0\\.0\\.1:8444|AdminAddr'` no longer contains stale default-HTTP assumptions.

## 5. Documentation, specs, and version

- [ ] 5.1 Update `docs/units/fnd/README.md`, `setup.md`, `state.md`, `calls/admin-http.md`, and `calls/cli.md` for HTTPS-by-default admin, `admin_tls`/`admin_tls_hosts`/`admin_public_url`, self-signed SAN/trust/fingerprint guidance, reverse-proxy examples (including cross-VPN plaintext + HTTPS public URL), and provider TLS key-encryption/backup notes; verify `go test ./docs`.
- [ ] 5.2 Update `docs/shared/project/test-catalog.md` (CAC-05 and related test descriptions), `docs/user/getting-started.md`, and `AGENTS.md` invariants for the new HTTPS-by-default/plaintext-boundary rule and admin TLS key storage; run `rg` for remaining loopback-only/admin HTTP statements and verify docs/layout tests pass.
- [ ] 5.3 Bump root `VERSION` from `2.2.0` to `3.0.0` (major: breaking default transport/URL change) and verify `go test ./internal/version` and `make test` pass.

## 6. Final verification

- [ ] 6.1 Run `make test` and `make vet`; verify both exit successfully with all provider, integration, and docs tests passing.

## Workflow follow-up

- Archive the change after verification passes and the user confirms.
- Commit the planning artifacts, implementation, docs, and version bump with clear commits.
