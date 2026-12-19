# AGENTS.md

## Repo shape

- Go module `github.com/basilyes/friends_network`; three static Linux binaries:
  - `cmd/fnd` → `fnd`: self-hosted provider (admin console HTTPS by default, publish-only lighthouse tunnels, SQLite, CAs, invites, hosts, observed activity).
  - `cmd/fnl` → `fnl`: public lighthouse/transfer node (claim/tunnel listener, one public TCP port per provider, Nebula lighthouse).
  - `cmd/fn` → `fn`: Linux device agent (local key custody, reconciliation, exposure, health).
- Main boundaries: `internal/provider`, `internal/lighthouse`, `internal/agent` + `internal/agentconfig`; shared contracts in `internal/apiv1`, `internal/pki`, `internal/signing`, `internal/tunnel`, `internal/db`.
- `docs/` is part of the contract, not just prose. API v1 is the call index `docs/shared/api.md`, the call pages under `docs/units/*/calls/`, the shared format pages under `docs/shared/`, plus `internal/apiv1/types.go`; Nebula design references are in `context/nebula.md`. `docs/layout_test.go` enforces that index, the call/process links, and every relative link.

## Commands

```sh
make build          # builds bin/fnd, bin/fn, bin/fnl with CGO_ENABLED=0
make test           # go test ./... -count=1
make test-docker    # go test ./... inside a container (nothing runs on the host)
make test-e2e-docker # multi-container provider/lighthouse/device topology
make test-e2e-nebula # real Nebula TUNs; two devices ping over the overlay
make vet
scripts/smoke.sh    # end-to-end CLI test; builds its own binaries/ports
make test-bootstrap # get-friendsnet.sh regression test (stubbed network/tools)
make dist           # linux/{amd64,arm64} bundles (binaries + install.sh + systemd templates) + SHA256SUMS under dist/ (cleans stale binary artifacts, keeps lighthouse ones)
make dist-lighthouse  # raw per-architecture Lighthouse image archives under dist/ (cleans stale lighthouse artifacts, keeps binary ones)
```

- Single package/test: `go test ./internal/provider -run TestGroupChangeReissuesCertificate -count=1`.
- Docs/example contract test: `go test ./docs`.
- Tests use `t.TempDir`, loopback ports, and stubbed agent commands; they do not need root, TUN devices, or systemd. `scripts/smoke.sh` requires `python3` (free-port selection and invite decoding) and also avoids real Nebula/systemd networking. `scripts/test-get-friendsnet.sh` (also `make test-bootstrap`) uses temporary directories plus stubbed `curl`/`wget`/`uname` and side-effect tools, and verifies `get-friendsnet.sh` without touching the host.
- `make test-e2e-docker` requires Docker Engine/Compose v2 and `python3`. It runs one container per simulated machine on a private bridge network, publishes no host ports, and never starts a friendsnet binary on the host. Use `KEEP_E2E_ROOT=1` to retain state and logs after a run.
- `make test-e2e-nebula` additionally requires `/dev/net/tun` and containers with `NET_ADMIN`/`NET_RAW`. It runs real Nebula on two devices and pings over the overlay (IPv4 and IPv6), including across a provider outage. It also publishes no host ports.
- There is no CI workflow, linter, or formatter config. Release gates are in `docs/release-checklist.md`; `make deb/rpm` requires `nfpm` to be installed separately.

## Invariants to preserve

- Provider state (`apiv1.State`) must stay free of device-local fields (paths, TUN, listen port, DNS, unsafe routes, hooks, firewall). Strict JSON decoding rejects unknown fields; do not add provider-controlled local fields.
- Provider-supplied exposure hints are advisory only. `expose.yaml` is the sole source of truth for device exposure; edits go through `fn expose` or the agent's validation/render path.
- `fn join --yes` must require both `--expected-cp` and `--expected-ca`; interactive join displays trust anchors before enrolling.
- Provider directory contains `config.json`, `provider.db` (SQLite WAL), and `master.key`. CA/control-plane private keys and the stored admin TLS private key are encrypted with the master key; a database-only backup is unusable. Use `fnd backup`/`fnd restore` for round trips.
- Defaults: provider state is `$XDG_DATA_HOME/friendsnet/provider` (normally
  `~/.local/share/friendsnet/provider`) with the admin listener at
  `127.0.0.1:8444` served over HTTPS (`admin_tls: true`; an omitted legacy key
  also means HTTPS); lighthouse state is
  `$XDG_DATA_HOME/friendsnet/lighthouse`; the agent defaults to `$FN_DIR` when
  set, else `/var/lib/friendsnet/agent`. `FND_DIR`/`FNL_DIR` override the
  provider/lighthouse defaults, and `--dir` overrides any component.
  `FRIENDSNET_MASTER_KEY` can override the provider master key file.
- Provider and lighthouse run as unprivileged systemd **user** services whose
  units are rendered from `deploy/systemd/*.service.in` by the release bundle
  installer (`install.sh`). `fnd init` and `fnl serve` create state only and
  never manage systemd. There is no system-wide provider/lighthouse deployment.
  `fnl` has no `init` subcommand: `config.json` is hand-written and the first
  `fnl serve` creates `state.json` atomically. The installer enables provider
  and lighthouse user units without starting them, and refuses to overwrite a
  unit serving another directory.
- The device agent is the only component that needs root: it owns TUN devices
  and network capabilities as `friendsnet-agent.service`. The installer installs
  the system units and enables and starts `friendsnet-agent.service` only when
  `fn` is selected (non-root invocation re-invokes only the `fn` phase through
  sudo; root invocation accepts only `fn`), detects the Nebula binary path, and
  warns when Nebula is missing.
  Provider/lighthouse init may print agent commands but must never install,
  enable, or run them.
- Provider has no device listener: only the configured admin listener is bound.
  It serves HTTPS by default with an auto-generated self-signed certificate
  stored in `provider.db` (private key encrypted with the master key);
  `admin_tls: false` is limited to loopback binds or non-loopback binds with an
  `https://` `admin_public_url`, and `admin_public_url` must always be an
  `https://` origin.
  Effective HTTPS sets `Secure` session cookies, HSTS, and origin checks against
  the configured origin; loopback plaintext does not. Hosts use a lighthouse
  transfer endpoint; the provider connects outbound to lighthouses and publishes
  provider-signed, host-encrypted state.
- Lighthouse must keep its admin listener loopback-only; public listeners are the claim/tunnel port, transfer TCP range, and Nebula UDP port. The transfer port serves host state and relays opaque invitation acceptance; it does not forward provider TLS.

## Schema, API, and docs changes

- Add provider migrations to `internal/provider/migrations.go` with a new sequential `Version` and a working `Down`; migrations run automatically in `provider.Open`, and `TestProviderMigrationsUpAndDown` checks up/down.
- If wire types or API behavior change, update the owning call page under `docs/units/*/calls/`, the matching `docs/shared/` format page, and the call index `docs/shared/api.md`, plus the fixtures in `docs/examples/`. `docs/docs_test.go` parses those examples and verifies rendered exposure, and `docs/layout_test.go` checks the index and links, so stale examples or pages fail tests.
- Keep API version compatibility explicit (`apiv1.Version` / advertised supported versions); incompatible agents must receive an actionable `incompatible_version` error.

## Versioning

- The root `VERSION` file is the release version source of truth (MAJOR.MINOR.PATCH, initially `1.0.0`); the Makefile reads it and stamps it into `fnd`, `fn`, and `fnl`. A Go test validates its format.
- Every OpenSpec change must update `VERSION` with semantic versioning: breaking changes increment major and reset minor/patch to zero; new capabilities or features increment minor and reset patch to zero; fixes, documentation, and tooling changes increment patch.

## Deployment notes

- `make dist` outputs `dist/friendsnet-linux-<arch>/` directories and
  `dist/friendsnet-linux-<arch>.tar.gz` tarballs, writing `SHA256SUMS` for those
  binary tarballs only. `install.sh` resolves binaries and
  `systemd/*.service.in` templates relative to itself (`$SCRIPT_DIR`); the
  extracted bundle works without a source checkout. From the repository, use
  `SRC=bin ./deploy/install.sh ...` after `make build` (or
  `SRC=dist/friendsnet-linux-<arch>`).
- `make dist-lighthouse` produces raw per-architecture Docker image archives at
  `dist/friendsnet-lighthouse-linux-<arch>.tar` (no `.tar.gz` wrapper bundles),
  which the release workflow attaches directly and lists in its release-wide
  `SHA256SUMS` alongside the binary tarballs and packages. The root
  `get-friendsnet.sh` bootstrap script downloads and verifies the latest release
  assets for `systemd` or `lighthouse-docker` into the current directory, fetches
  compose/environment files from the release tag's repository source for the
  Docker shape, prints startup instructions, and never invokes `install.sh`,
  `systemctl`, `sudo`, or `docker`. Its regression test is
  `scripts/test-get-friendsnet.sh` (`make test-bootstrap`).
- Provider needs no inbound public port. A public lighthouse needs claim/tunnel TCP, the configured transfer TCP range, and Nebula UDP opened in the host firewall; systemd units are in `deploy/systemd/`.

## OpenSpec

This repo is OpenSpec-enabled. Use the OpenSpec skills under `.agents/skills/` via the `skill` tool for planning, implementation, verification, and archive work instead of hand-editing `openspec/` specs. `openspec list --json` is the source of truth for change status.

When archiving a change, commit the archive/spec updates and then create a local git tag `v$(cat VERSION)` on the archive commit; do not push the tag. If the tag already exists, report it and do not overwrite it.
