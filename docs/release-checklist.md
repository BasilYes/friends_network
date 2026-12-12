# Release checklist

- [x] `go test ./...` passes.
- [x] `go vet ./...` passes.
- [x] `scripts/smoke.sh` completes against clean temporary directories.
- [x] `make dist` builds static `fnd`, `fn`, and `fnl` for linux/amd64 and
      linux/arm64 and writes `SHA256SUMS`.
- [x] Each artifact reports the expected version with `<binary> version`.
- [x] API version is documented in `docs/api-v1.md` and advertised by the
      provider.
- [x] Migrations are tested up and down; a backup/restore round trip preserves
      networks, CAs, hosts, and lighthouse registrations.
- [x] Claim/transfer limits are exercised (single-use code, transfer port
      conflict, connection close when provider offline, claim rate limit,
      pending-claim limit, transfer connection limit).
- [x] Documentation examples parse (`go test ./docs`).
- [x] `scripts/smoke.sh` exercises the provider, lighthouse, invite, join, sync,
      and exposure CLI paths against temporary directories and passes
      `--yes --no-service`; it leaves `$HOME/.config/systemd/user` untouched.
- [ ] The user-service path is signed off on a real session: `fnd init` and
      `fnl init` install and start units, survive a logout/login with linger
      enabled, and `fnd`/`fnl` report healthy. Waived for the current change
      with a recorded note; complete this gate before publishing a release.
- [x] `SYSTEM_WIDE=1 deploy/install.sh` remains the documented opt-in for the
      legacy root-owned provider/lighthouse units and `/var/lib/friendsnet`.
- [x] A real-Nebula multi-container test enrolls two devices, creates TUN
      interfaces, and pings them over IPv4 and IPv6, including across a
      provider outage (`make test-e2e-nebula`).
- [x] `make lighthouse-image` builds a per-architecture `type=docker` archive
      with the release version; each archive loads with `docker load` and
      `fnl version` reports that version.
- [x] The loaded image reports the pinned Nebula version with
      `nebula -version` and runs as UID/GID 10001 with `id`.
- [x] `make dist-lighthouse` produces
      `dist/friendsnet-lighthouse-<version>-linux-<arch>.tar.gz` bundles
      containing the image archive, compose file, environment example, guides,
      and `SHA256SUMS`; extraction and `sha256sum -c` pass.
- [x] `docker compose config` accepts the shipped compose and environment
      example, and a fresh named volume starts, passes `fnl health`, and keeps
      state across a restart.
- [x] `scripts/smoke-lighthouse-image.sh` passes on a clean Docker host
      (`make test-lighthouse-image`).
- [x] Known limitations are listed (Linux v1, no mobile, no subnet router/exit
      node, no HA provider, manual CA rotation only).

## Known limitations

- Linux only; macOS, Windows, and mobile agents are out of scope for v1.
- The provider and lighthouse default to unprivileged XDG user services; root
  deployments must opt in with `SYSTEM_WIDE=1 deploy/install.sh`.
- No global directory, account system, or provider-to-provider API.
- No subnet routers, exit nodes, or automated data-plane relays.
- Automatic CA rotation is not performed; rotation is a staged manual action.
- Control-plane identity rotation invalidates existing invites and requires a
  new trusted distribution.
- The lighthouse can deny service or observe metadata; provider-signed,
  host-encrypted envelopes prevent it from reading or forging host state.
- A compromised provider can mint certificates for its own network; a compromised
  device exposes its memberships.
