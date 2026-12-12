# friends_network

A federated Nebula mesh: a private provider at home, a public lighthouse that
serves cached control-plane state and relays invitation acceptance, and a Linux
device agent that owns its keys and exposure policy.

- [`docs/provider.md`](docs/provider.md) — install, initialize, and run `fnd`; networks, invites, hosts, backup
- [`docs/lighthouse.md`](docs/lighthouse.md) — run `fnl` as an unprivileged user service with a child Nebula
- [`docs/lighthouse-docker.md`](docs/lighthouse-docker.md) — run the lighthouse container
- [`docs/agent.md`](docs/agent.md) — install, join, expose, and run `fn`
- [`docs/api-v1.md`](docs/api-v1.md) — API and config contract
- [`docs/exposure.md`](docs/exposure.md) — device-owned firewall exposure
- [`docs/certificate-lifecycle.md`](docs/certificate-lifecycle.md) — renewal, rotation, revocation
- [`docs/integration-tests.md`](docs/integration-tests.md) — full-path test catalog and coverage gaps
- [`docs/release-checklist.md`](docs/release-checklist.md) — release gates

Build with `make build`, test with `make test` (or `make test-docker` to keep
all test processes in a container), run the multi-machine Docker topology with
`make test-e2e-docker`, run the real-Nebula ping test with
`make test-e2e-nebula`, build binary release artifacts with `make dist`, and
build the offline lighthouse container bundle with `make dist-lighthouse`.

For a fresh deployment, start with [provider.md](docs/provider.md), then
[lighthouse.md](docs/lighthouse.md) or
[lighthouse-docker.md](docs/lighthouse-docker.md), then
[agent.md](docs/agent.md). The provider and lighthouse run as unprivileged
systemd user services; the device agent remains a privileged system service.
