# Release checklist

Releases are published by the `.github/workflows/release.yml` GitHub Actions
workflow when a tag matching `v*` is pushed. The tag must equal
`v$(cat VERSION)` (with `VERSION` at `3.1.0`, push `v3.1.0`); a mismatch fails
before any build or publication, and non-`v*` tags are ignored. The workflow
runs the release gates below, builds the artifacts, attaches a release-wide
`SHA256SUMS` covering every other uploaded asset, and creates a non-draft GitHub
Release named after the tag with generated release notes. Re-running the
workflow for an existing tag replaces the release assets instead of failing.

- [x] `go test ./...` passes.
- [x] `go vet ./...` passes.
- [x] `scripts/smoke.sh` completes against clean temporary directories.
- [x] `make dist` builds static `fnd`, `fn`, and `fnl` for linux/amd64 and
      linux/arm64 into stable `dist/friendsnet-linux-<arch>/` directories and
      `dist/friendsnet-linux-<arch>.tar.gz` tarballs containing `install.sh` and
      the systemd unit templates, and writes `SHA256SUMS`.
- [x] Each artifact reports the expected version with `<binary> version`.
- [x] API version is documented in `docs/shared/api.md` and the call pages, and
      advertised by the provider.
- [x] Migrations are tested up and down; a backup/restore round trip preserves
      networks, CAs, hosts, and lighthouse registrations.
- [x] Claim/transfer limits are exercised (manual single-use code with TTL,
      auto-accept and approval modes, duplicate-network rejection, transfer port
      conflict, UDP range exhaustion, connection close when provider offline,
      claim rate limit, pending-claim limit, transfer connection limit).
- [x] One lighthouse instance serves two networks for one provider: both bindings
      provision, each gets distinct transfer/UDP ports, and each cache serves only
      its own state (`go test ./internal/integration`).
- [x] The first `fnl serve` initializes state from a hand-written `config.json`
      and prints no claim URL; the operator mints one with
      `fnl claim code [--ttl]`. `fnl revoke` targets one binding and never mints
      a replacement URL.
- [x] A legacy single-binding lighthouse state and provider registration migrate
      automatically; rollback to an older binary requires the matching state or
      database backup.
- [x] Documentation examples parse (`go test ./docs`).
- [x] `scripts/smoke.sh` exercises the provider, lighthouse, invite, join, sync,
      and exposure CLI paths against temporary directories; it writes
      `config.json` directly and leaves `$HOME/.config/systemd/user` untouched.
- [x] The release bundle installer is signed off on a real session: it installs
      the selected `fnd`/`fnl` user units with absolute paths, enables linger,
      enables user units without starting them so they stay stopped until
      initialized, and `fnd`/`fnl` report healthy once started.
- [x] The bundle installer rejects `fnd`/`fnl` when invoked as root, installs
      only `fn` system units in the root phase, enables and starts
      `friendsnet-agent.service`, and provides no system-wide provider or
      lighthouse deployment.
- [x] Joining a device automatically enables and starts its membership unit
      through `enable_command`, and `fn leave` disables and stops it through
      `disable_command`; installer tests assert `enable --now` for the agent
      while user units are enabled without starting.
- [x] A real-Nebula multi-container test enrolls two devices, creates TUN
      interfaces, and pings them over IPv4 and IPv6, including across a
      provider outage (`make test-e2e-nebula`).
- [x] `make lighthouse-image` builds a per-architecture `type=docker` archive
      tagged `friendsnet/fnl:latest` with the release version stamped into the
      binary; each archive loads with `docker load` and `fnl version` reports
      that version.
- [x] The loaded image reports the pinned Nebula version with
      `nebula -version` and runs as UID/GID 10001 with `id`.
- [x] `make dist-lighthouse` produces stable raw
      `dist/friendsnet-lighthouse-linux-<arch>.tar` Docker image archives (no
      `.tar.gz` wrapper bundles) and no stale bundle directories; each archive
      loads directly with `docker load` as `friendsnet/fnl:latest`.
- [x] `make dist` replaces the stable binary-release directories and tarballs
      but leaves `dist/lighthouse/` image archives and raw
      `friendsnet-lighthouse-linux-*.tar` archives untouched; `SHA256SUMS`
      covers only the binary tarballs. Similarly, `make dist-lighthouse`
      replaces the stable raw lighthouse image archives before rebuilding them.
      `make clean` still wipes `dist/`.
- [x] `docker compose config` accepts the shipped compose and environment
      example, and a fresh named volume starts, passes `fnl health`, and keeps
      state across a restart.
- [x] `scripts/smoke-lighthouse-image.sh` passes on a clean Docker host
      (`make test-lighthouse-image`).
- [x] The tag-triggered GitHub release workflow enforces a `v*` tag equal to
      `v$(cat VERSION)`, runs `go test ./...`, `go vet ./...`, and
      `scripts/smoke.sh` before building, attaches the binary tarballs, raw
      Lighthouse image `.tar` archives, plus the `.deb`/`.rpm` packages and a
      release-wide `SHA256SUMS` covering every other uploaded file, publishes a
      non-draft release with generated notes, and replaces assets on re-runs
      with `--clobber`.
- [x] `get-friendsnet.sh` selects `systemd` or `lighthouse-docker` (interactive
      menu on a terminal, non-interactive arguments otherwise), detects or
      overrides `amd64`/`arm64`, verifies release assets against
      `SHA256SUMS`, stages flat files for the selected shape, fetches compose
      and environment files from the release tag's source, prints next steps,
      and never invokes `install.sh`, `systemctl`, `sudo`, or `docker`;
      `make test-bootstrap` passes.
- [x] Known limitations are listed (Linux v1, no mobile, no subnet router/exit
      node, no HA provider, manual CA rotation only).

## Known limitations

- Linux only; macOS, Windows, and mobile agents are out of scope for v1.
- The provider and lighthouse are always unprivileged XDG user services; there
  is no system-wide provider or lighthouse deployment.
- No global directory, account system, or provider-to-provider API.
- No subnet routers, exit nodes, or automated data-plane relays.
- Automatic CA rotation is not performed; rotation is a staged manual action.
- Control-plane identity rotation invalidates existing invites and requires a
  new trusted distribution.
- The lighthouse can deny service or observe metadata; provider-signed,
  host-encrypted envelopes prevent it from reading or forging host state.
- A lighthouse state file and provider database written by this version use the
  binding model and distinct registration/instance IDs. Older binaries cannot
  read them safely; roll back with the pre-upgrade backups.
- A compromised provider can mint certificates for its own network; a compromised
  device exposes its memberships.
