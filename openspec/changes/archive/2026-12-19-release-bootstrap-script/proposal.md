# Proposal

## Why

The Lighthouse Docker release currently publishes a `.tar.gz` bundle whose
contents include the actual Docker image archive `.tar`, so users must unpack
an archive to reach another archive before they can `docker load` it. Operators
also have no single entry point that fetches the release files they need for a
chosen installation shape into their working directory and explains how to
start from there.

This is a distribution/tooling change only; the `fnd`, `fn`, and `fnl` programs
and their runtime behavior do not change. It needs a **minor** semantic
version bump: `3.0.4` to `3.1.0`.

## What Changes

- Replace the nested Lighthouse Docker release bundles
  (`friendsnet-lighthouse-linux-<arch>.tar.gz` containing
  `friendsnet-lighthouse-linux-<arch>.tar`) with direct raw per-architecture
  Docker image archives published as release assets. Update `make
  dist-lighthouse` and the release workflow/checksum manifest accordingly.
- Add a project-root `get-friendsnet.sh` bootstrap script that:
  - Lets the operator choose `Systemd install` or `Lighthouse Docker` via an
    interactive menu on a terminal, with non-interactive selection arguments
    for scripts (and fails rather than guessing when no selection is given off
    a terminal).
  - Detects the host architecture (`amd64`/`arm64`) with an explicit override.
  - Resolves the latest GitHub release for `basilyes/friends_network`,
    downloads the selected assets into the current folder, and verifies the
    downloaded release assets against the release-wide `SHA256SUMS`.
  - For `Systemd install`, downloads and extracts
    `friendsnet-linux-<arch>.tar.gz` flat into the current folder so `fnd`,
    `fn`, `fnl`, `install.sh`, and `systemd/` are present, then prints the
    install and start instructions.
  - For `Lighthouse Docker`, downloads the raw
    `friendsnet-lighthouse-linux-<arch>.tar` into the current folder, fetches
    `deploy/compose/lighthouse.yml` and `deploy/compose/lighthouse.env.example`
    from that release tag's GitHub repository source as `compose.yml` and
    `lighthouse.env.example`, then prints the `docker load`, `.env`, `docker
    compose up -d`, and claim/health instructions.
- Update docs, the release checklist, and tests for the raw Lighthouse archive
  and the new bootstrap script.

## Capabilities

### New Capabilities

- `release-bootstrap`: Operator-facing bootstrap script behavior: install-shape
  selection, architecture handling, latest-release lookup and download into the
  current folder, checksum verification, staged files for each shape, and the
  printed startup instructions.

### Modified Capabilities

- `lighthouse-container`: The Lighthouse Docker release asset becomes the raw
  per-architecture image archive instead of a nested `.tar.gz` bundle carrying
  another `.tar`; compose and environment example files are fetched from the
  release tag's repository source by the bootstrap script.
- `release-automation`: The release workflow attaches raw Lighthouse image
  `.tar` archives rather than `.tar.gz` bundles, and the release-wide
  `SHA256SUMS` covers the raw archives.
- `release-versioning`: Stable Lighthouse archive naming applies to the raw
  `friendsnet-lighthouse-linux-<arch>.tar` release asset rather than a
  `friendsnet-lighthouse-linux-<arch>.tar.gz` bundle.

## Impact

- Build/release: `Makefile` (`dist-lighthouse`), `.github/workflows/release.yml`,
  `VERSION`, `AGENTS.md`.
- New files: root `get-friendsnet.sh` and its regression test script.
- Docs: `README.md`, `docs/units/fnl/deploy-docker.md`,
  `docs/user/getting-started.md`, `docs/shared/project/release-checklist.md`.
- OpenSpec specs: new `release-bootstrap`; modified `lighthouse-container`,
  `release-automation`, and `release-versioning`.
- No Go application code, API, database schema, or runtime behavior changes.
