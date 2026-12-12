# Proposal

## Why

Running a public lighthouse currently means installing `fnl` and a Nebula binary
on the host and wiring systemd by hand. The existing compose file builds from
source, assumes host networking, and runs `fnl serve` against an empty volume, so
it cannot boot a fresh deployment. At the same time, taking a network from zero
to enrolled devices is spread across `docs/deployment.md`, `docs/lighthouse.md`,
and `docs/quickstart.md`, with no single walkthrough.

Operators need an offline-installable lighthouse bundle, a compose file that can
boot from an empty volume, and one enrollment guide that covers provider,
lighthouse, invite, device, and cleanup.

## What Changes

- Build a production `fnl` image that embeds the pinned official Nebula binary,
  stamps the build version, runs as a non-root UID, and exposes a truthful
  `fnl health` check.
- Add an idempotent entrypoint that initializes the lighthouse from environment
  configuration when the state volume is empty, prints the claim URL, and then
  serves. `FNL_AUTO_INIT=0` refuses to initialize and prints recovery steps.
- Let `fnl` supervise Nebula as a child process when no `nebula_*_command` is
  configured and systemd is not running. Explicit commands and systemd
  deployments keep precedence. Start only after config validation, `SIGHUP` on
  updates, stop on revoke, and restart with backoff.
- Write the provisioned `config.yml` atomically before supervising or reloading.
- Replace the source-build compose file with a production image-only compose:
  bridge networking, published claim, one transfer port, and Nebula UDP; the
  admin endpoint stays unpublished and is reached through `docker compose exec`.
  Add container hardening and a non-root volume contract.
- Add per-arch release bundles containing the loadable image tar, compose file,
  environment example, and guide, plus a container smoke test. Keep the existing
  binary `make dist` independent of Docker.
- Add `docs/lighthouse-docker.md` and `docs/enrollment-guide.md`, link them from
  `README.md` and `docs/deployment.md`, and update the release checklist.

Out of scope: containerizing the provider or device agent, granting the
lighthouse container access to the Docker socket, publishing images to a
registry, and changing the provider control plane or wire protocol.

## Capabilities

### New Capabilities

- `lighthouse-container`: image contents and supply chain, first-run
  initialization, claim URL recovery, version reporting, non-root runtime and
  volume ownership, health check, published port contract, and the release
  bundle.

### Modified Capabilities

- `lighthouse-enrollment`: add the self-supervised Nebula fallback and state the
  precedence between explicit process commands, systemd, and bundled child
  supervision, including start, reload, revoke, and restart behavior.

## Impact

- Code: `internal/lighthouse` (Nebula child supervision, atomic config write),
  `cmd/fnl` (health command and graceful shutdown), and tests.
- Packaging: `deploy/docker/Dockerfile.fnl`, a new entrypoint, `Makefile` image
  and bundle targets, and `deploy/compose/lighthouse.yml` plus an environment
  example.
- Docs: new lighthouse container guide and end-to-end enrollment guide; updates
  to `README.md`, `docs/deployment.md`, `docs/lighthouse.md`, and
  `docs/release-checklist.md`.
- Tests: unit tests for supervision selection and lifecycle, a container smoke
  test for auto-init, non-root volume ownership, health, claim-code rotation,
  and restart persistence.
- Operations: bridge networking changes firewall handling (Docker bypasses
  `ufw` for published ports) and moves operator admin commands to
  `docker compose exec`.
