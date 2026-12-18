# Proposal

## Why

The release workflow's `go install .../nfpm@v2.49.2` step fails because nFPM
v2.49.0+ requires Go 1.27.4 while the project and `setup-go` use Go 1.27.3
(`GOTOOLCHAIN=local`). Pinning a compatible nFPM version restores the release
workflow without changing the repository's Go version. This is a tooling fix and
requires a **patch** version bump: `3.0.3` to `3.0.4`.

## What Changes

- Pin the workflow's nFPM installation to `v2.48.0`, which requires Go 1.26.4
  and supports `contents[].expand: true` used by `packaging/nfpm.yaml`.
- Bump root `VERSION` from `3.0.3` to `3.0.4`.

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

_None._ This is a tooling fix restoring the already-specified release workflow;
no spec-level behavior changes.

## Impact

- `.github/workflows/release.yml` and `VERSION`.
- Keeps `go.mod` at Go 1.27.3 and avoids downloading an extra Go toolchain in
  GitHub Actions.
- The failed `v3.0.3` tag remains unchanged; the next tag (`v3.0.4`) carries the
  fix.
