# Proposal

## Why

Releases are currently assembled by hand from `make dist`, `make dist-lighthouse`,
and `make deb`/`make rpm`, so publishing depends on a local host and is easy to
leave partial or inconsistent. A tag-triggered GitHub Actions workflow makes the
release deterministic: tagged commits are verified, built for both supported
architectures, checksummed, and attached to the GitHub Release in one run.

This is a tooling change and requires a **patch** version bump: `3.0.1` to
`3.0.2`.

## What Changes

- Add a release workflow that runs on pushed `v*` tags and refuses to continue
  unless the tag is exactly `v$(cat VERSION)`.
- Run the automated release gates before building: `go test ./...`,
  `go vet ./...`, and `scripts/smoke.sh`.
- Build every documented release artifact on `ubuntu-latest`:
  binary bundles from `make dist`, lighthouse bundles from `make dist-lighthouse`
  (with QEMU/buildx for `linux/arm64`), and `deb`/`rpm` packages from
  `make deb rpm` (installing `nfpm`).
- Generate a release-wide `SHA256SUMS` covering every uploaded asset and publish
  a non-draft GitHub Release named after the tag with generated release notes.
- Make re-runs replace the assets on an existing release instead of failing.
- Document the tag-based release flow in the repository's release guidance.

## Capabilities

### New Capabilities

- `release-automation`: tag-triggered GitHub Actions verification, artifact
  assembly, checksum generation, and GitHub Release publication.

### Modified Capabilities

_None._

## Impact

- New `.github/workflows/release.yml` workflow and release asset staging logic.
- Release guidance updates under `docs/` and `README.md`.
- Root `VERSION` bumped from `3.0.1` to `3.0.2`.
- Relies on GitHub-hosted `ubuntu-latest` runners, the repository
  `GITHUB_TOKEN` with `contents: write`, Docker buildx/QEMU for arm64
  lighthouse images, and `nfpm` installed during the workflow.
