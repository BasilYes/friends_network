# Proposal

## Why

The tag-triggered release workflow fails at `make deb rpm` because nFPM does not
expand `${ARCH}` inside `contents[].src` unless the entry sets `expand: true`.
The workflow also emits Node.js 20 deprecation warnings because its action
majors still target Node 20. Both prevent a clean release run and should be
fixed together. This is a fix/tooling change and requires a **patch** version
bump: `3.0.2` to `3.0.3`.

## What Changes

- Add `expand: true` to the three `packaging/nfpm.yaml` contents entries so
  `${ARCH}` resolves to `dist/friendsnet-linux-<arch>/...` for both
  architectures.
- Update `.github/workflows/release.yml` actions to Node 24 majors:
  `actions/checkout@v7`, `actions/setup-go@v7`,
  `docker/setup-qemu-action@v4`, and `docker/setup-buildx-action@v4`.
- Bump root `VERSION` from `3.0.2` to `3.0.3`.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

_None._ This is a tooling fix that restores the already-specified packaging and
release behavior; no spec-level behavior changes.

## Impact

- `packaging/nfpm.yaml`, `.github/workflows/release.yml`, and `VERSION`.
- `make deb rpm` works with the pinned nFPM when `dist/friendsnet-linux-<arch>/`
  binaries exist.
- The next pushed release tag (`v3.0.3`) avoids Node 20 deprecation warnings;
  the failed `v3.0.2` tag remains unchanged.
