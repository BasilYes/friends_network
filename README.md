# friends_network

A federated Nebula mesh: a private provider at home, a public lighthouse that
serves cached control-plane state and relays invitation acceptance, and a Linux
device agent that owns its keys and exposure policy.

Start at [docs/README.md](docs/README.md). It has four doors:

- [docs/units/](docs/units/) — per-component reference: provider (`fnd`),
  lighthouse (`fnl`), device agent (`fn`), including setup, on-disk state, CLIs,
  admin endpoints, and every call each unit owns.
- [docs/processes/](docs/processes/) — end-to-end flows with Mermaid sequence
  diagrams: claim, enrollment, state publication, renewal, revocation, CA and
  identity rotation, reconciliation, exposure, activity reporting.
- [docs/shared/](docs/shared/) — wire formats and contracts. The call index is
  [docs/shared/api.md](docs/shared/api.md); framing, host authentication, sealed
  boxes, state, invites, tunnel and enrollment messages, error codes, addressing,
  and the exposure format each have one page.
- [docs/user/](docs/user/) — operator journeys:
  [getting started](docs/user/getting-started.md) and
  [joining a device](docs/user/join-a-device.md).

Build with `make build`, test with `make test` (or `make test-docker` to keep
all test processes in a container), run the multi-machine Docker topology with
`make test-e2e-docker`, run the real-Nebula ping test with
`make test-e2e-nebula`, run the release installer and bootstrap script tests
with `make test-installer` and `make test-bootstrap`, build binary release
artifacts with `make dist`, and build raw per-architecture Lighthouse container
image archives with `make dist-lighthouse`.

For a fresh deployment, read
[docs/user/getting-started.md](docs/user/getting-started.md). The provider and
lighthouse run as unprivileged systemd user services; the device agent remains a
privileged system service.

## Bootstrap release files

From a dedicated directory on a fresh host, download and run the project-root
`get-friendsnet.sh` script to download and verify the latest GitHub release
files for the installation shape you need:

```sh
curl -fsSL https://raw.githubusercontent.com/BasilYes/friends_network/refs/heads/main/get-friendsnet.sh | bash -s -- systemd
# or, on a Lighthouse Docker host:
curl -fsSL https://raw.githubusercontent.com/BasilYes/friends_network/refs/heads/main/get-friendsnet.sh | bash -s -- lighthouse-docker
```

When piping the script, pass the shape (`systemd` or `lighthouse-docker`) as
shown; the interactive menu is only available when running the script
directly on a terminal:

```sh
./get-friendsnet.sh systemd
./get-friendsnet.sh lighthouse-docker
```

- `systemd` downloads and verifies `friendsnet-linux-<arch>.tar.gz` and
  extracts `fnd`, `fn`, `fnl`, `install.sh`, and `systemd/` flat into the
  current directory.
- `lighthouse-docker` downloads and verifies the raw
  `friendsnet-lighthouse-linux-<arch>.tar` image archive and fetches
  `compose.yml` and `lighthouse.env.example` from the release tag's repository
  source.

Each choice prints the next install and start commands. For the `systemd`
shape, run `./install.sh fnd fnl` (or `./install.sh` for the component picker),
initialize the provider with `fnd init`, and start the installed user units
with `systemctl --user start friendsnet-provider.service` (plus your lighthouse
unit). For `lighthouse-docker`, load the archive with
`docker load -i friendsnet-lighthouse-linux-<arch>.tar`, copy
`lighthouse.env.example` to `.env` and set `FNL_PUBLIC_HOST` and ports, then
run `docker compose up -d` and `docker compose exec lighthouse fnl claim code`
(and `fnl health` to verify).

With no selection on a terminal the script shows an interactive menu; off a
terminal pass `systemd` or `lighthouse-docker`. Architecture is detected from
`uname -m` and can be overridden with `--arch amd64|arm64`. The script verifies
release assets against the release-wide `SHA256SUMS` and never invokes
`install.sh`, `systemctl`, `sudo`, or `docker` itself.

## Releases

Releases are verified, built, and published by the GitHub Actions workflow in
`.github/workflows/release.yml`. Tags must match `v*`, and the tag must equal
`v$(cat VERSION)`; a mismatch fails before any build or publication, and
non-`v*` tags do not trigger the workflow. For example, with `VERSION` set to
`3.1.0`:

```sh
git tag v3.1.0
git push origin v3.1.0
```

The workflow runs `go test ./...`, `go vet ./...`, and `scripts/smoke.sh` before
building artifacts with `make dist`, `make dist-lighthouse`, and `make deb rpm`.
It publishes a non-draft GitHub Release named after the tag with generated
release notes and these assets: `friendsnet-linux-amd64.tar.gz`,
`friendsnet-linux-arm64.tar.gz`, `friendsnet-lighthouse-linux-amd64.tar`,
`friendsnet-lighthouse-linux-arm64.tar`, `friendsnet-linux-amd64.deb`,
`friendsnet-linux-arm64.deb`, `friendsnet-linux-amd64.rpm`,
`friendsnet-linux-arm64.rpm`, and a release-wide `SHA256SUMS` covering every
other uploaded asset. Re-running the workflow for an existing tag replaces the
release's assets instead of failing.
