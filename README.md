# friends_network

A federated Nebula mesh: a private provider at home, a public lighthouse that
forwards control-plane traffic, and a Linux device agent that owns its keys and
exposure policy.

- [`docs/quickstart.md`](docs/quickstart.md) — join a network as a friend
- [`docs/provider.md`](docs/provider.md) — run `fnd`
- [`docs/lighthouse.md`](docs/lighthouse.md) — run `fnl`
- [`docs/agent.md`](docs/agent.md) — run `fn`
- [`docs/api-v1.md`](docs/api-v1.md) — API and config contract
- [`docs/exposure.md`](docs/exposure.md) — device-owned firewall exposure
- [`docs/certificate-lifecycle.md`](docs/certificate-lifecycle.md) — renewal, rotation, revocation
- [`docs/deployment.md`](docs/deployment.md) — provider-at-home and lighthouse hosting
- [`docs/release-checklist.md`](docs/release-checklist.md) — release gates

Build with `make build`, test with `make test`, and build release artifacts with
`make dist`.
