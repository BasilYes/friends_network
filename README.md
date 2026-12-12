# friends_network

A federated Nebula mesh: a private provider at home, a public lighthouse that
serves cached control-plane state and relays invitation acceptance, and a Linux
device agent that owns its keys and exposure policy.

- [`docs/quickstart.md`](docs/quickstart.md) — join a network as a friend
- [`docs/enrollment-guide.md`](docs/enrollment-guide.md) — take a network from zero to enrolled devices
- [`docs/provider.md`](docs/provider.md) — run `fnd`
- [`docs/lighthouse.md`](docs/lighthouse.md) — run `fnl`
- [`docs/lighthouse-docker.md`](docs/lighthouse-docker.md) — run the lighthouse container
- [`docs/agent.md`](docs/agent.md) — run `fn`
- [`docs/api-v1.md`](docs/api-v1.md) — API and config contract
- [`docs/exposure.md`](docs/exposure.md) — device-owned firewall exposure
- [`docs/certificate-lifecycle.md`](docs/certificate-lifecycle.md) — renewal, rotation, revocation
- [`docs/deployment.md`](docs/deployment.md) — provider-at-home and lighthouse hosting
- [`docs/integration-tests.md`](docs/integration-tests.md) — full-path test catalog and coverage gaps
- [`docs/release-checklist.md`](docs/release-checklist.md) — release gates

Build with `make build`, test with `make test` (or `make test-docker` to keep
all test processes in a container), run the multi-machine Docker topology with
`make test-e2e-docker`, run the real-Nebula ping test with
`make test-e2e-nebula`, build binary release artifacts with `make dist`, and
build the offline lighthouse container bundle with `make dist-lighthouse`.

For a fresh deployment, start with the
[enrollment guide](docs/enrollment-guide.md) and the
[container guide](docs/lighthouse-docker.md).
