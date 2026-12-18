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
`make test-e2e-nebula`, build binary release artifacts with `make dist`, and
build the offline lighthouse container bundle with `make dist-lighthouse`.

For a fresh deployment, read
[docs/user/getting-started.md](docs/user/getting-started.md). The provider and
lighthouse run as unprivileged systemd user services; the device agent remains a
privileged system service.

## Releases

Releases are verified, built, and published by the GitHub Actions workflow in
`.github/workflows/release.yml`. Tags must match `v*`, and the tag must equal
`v$(cat VERSION)`; a mismatch fails before any build or publication, and
non-`v*` tags do not trigger the workflow. For example, with `VERSION` set to
`3.0.2`:

```sh
git tag v3.0.2
git push origin v3.0.2
```

The workflow runs `go test ./...`, `go vet ./...`, and `scripts/smoke.sh` before
building artifacts with `make dist`, `make dist-lighthouse`, and `make deb rpm`.
It publishes a non-draft GitHub Release named after the tag with generated
release notes and these assets: `friendsnet-linux-amd64.tar.gz`,
`friendsnet-linux-arm64.tar.gz`, `friendsnet-lighthouse-linux-amd64.tar.gz`,
`friendsnet-lighthouse-linux-arm64.tar.gz`, `friendsnet-linux-amd64.deb`,
`friendsnet-linux-arm64.deb`, `friendsnet-linux-amd64.rpm`,
`friendsnet-linux-arm64.rpm`, and a release-wide `SHA256SUMS` covering every
other uploaded asset. Re-running the workflow for an existing tag replaces the
release's assets instead of failing.
