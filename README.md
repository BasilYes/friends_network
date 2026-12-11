# friends_network

A federated Nebula mesh: a private provider at home, a public lighthouse that
serves cached control-plane state and relays invitation acceptance, and a Linux
device agent that owns its keys and exposure policy.

- [`docs/quickstart.md`](docs/quickstart.md) — join a network as a friend
- [`docs/provider.md`](docs/provider.md) — run `fnd`
- [`docs/lighthouse.md`](docs/lighthouse.md) — run `fnl`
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
`make test-e2e-nebula`, and build release artifacts with `make dist`.
