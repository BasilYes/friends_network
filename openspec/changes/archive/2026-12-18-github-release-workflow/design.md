# Design

## Context

The repository has no `.github/` directory or CI configuration today. Release
artifacts are produced by existing Makefile targets: `make dist` builds static
`fnd`/`fn`/`fnl` bundles and `dist/SHA256SUMS`, `make dist-lighthouse` builds
per-architecture lighthouse image archives and offline bundles through Docker
buildx, and `make deb rpm` packages the binaries with `nfpm`. The root `VERSION`
file is the release version source of truth, and the `release-versioning` spec
defines stable, versionless artifact names. See `proposal.md` for motivation
and the `release-automation` spec delta for the required behavior.

## Goals / Non-Goals

**Goals:**

- One tag-triggered workflow that verifies the tag matches `VERSION`, runs the
  automated release gates, builds every documented artifact on a clean GitHub
  runner, checksums them, and publishes a GitHub Release.
- Reuse the existing Makefile targets so local and CI release artifacts stay
  identical.
- Keep the workflow self-contained with no repository secrets beyond the
  automatic `GITHUB_TOKEN`.

**Non-Goals:**

- Automatic tag creation, draft or prerelease handling, or release signing /
  artifact attestation.
- Publishing the lighthouse image to a container registry.
- Adding branch/PR CI workflows or changing the existing Makefile artifact
  layout.
- Running privileged or real-Nebula E2E tests (`make test-e2e-*`) in the
  release workflow.

## Decisions

- **Workflow trigger and permissions**: `.github/workflows/release.yml` triggers
  on `push.tags: ["v*"]`, uses a single `ubuntu-latest` job, and requests
  `permissions: contents: write` only. Keeping one job means the release is
  published once, only after all gates, builds, and checksums succeed.
- **Version check first**: an early shell step compares `${GITHUB_REF_NAME}` to
  `v$(cat VERSION)` and exits non-zero on mismatch. This runs before expensive
  builds and keeps `VERSION` authoritative. Alternative: running on all tags and
  warning on mismatch, rejected because it could publish a mislabelled release
  or fail late.
- **Toolchain setup**: `actions/checkout`, `actions/setup-go` reading the Go
  version from `go.mod`, `docker/setup-qemu-action`, and
  `docker/setup-buildx-action`. QEMU is required because `make dist-lighthouse`
  builds `linux/arm64` images on an `amd64` runner. `nfpm` is installed with `go
  install github.com/goreleaser/nfpm/v2/cmd/nfpm@<pinned version>` rather than a
  third-party action, so the tool version is explicit and reproducible.
- **Gates**: run `go test ./...`, `go vet ./...`, and `scripts/smoke.sh` as
  separate steps before building artifacts. `ubuntu-latest` provides `python3`
  for the smoke script; smoke and tests stay in temporary directories.
- **Build order**: `make dist` first (it creates the architecture bundles used by
  the packages), then `make dist-lighthouse` (the slowest step, using QEMU), then
  `make deb rpm`. All targets take `VERSION` from the checked-out tag's file.
- **Release staging and checksums**: copy only the uploadable files (binary
  tarballs, lighthouse tarballs, and `.deb`/`.rpm` packages) into a temporary
  staging directory, then generate a fresh `SHA256SUMS` there covering every
  staged file. This avoids uploading directories or `dist/lighthouse/` archives,
  and keeps `make dist`'s own `dist/SHA256SUMS` semantics unchanged. Alternative:
  uploading `dist/SHA256SUMS` directly, rejected because it covers only the
  binary tarballs.
- **Release publication with `gh` CLI**: use the GitHub-hosted `gh` command with
  `GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}`. Create the release when it does not
  exist (`gh release create "$TAG" --title "$TAG" --generate-notes
  --verify-tag`), then upload staged assets with `--clobber`. On a re-run the
  existing release is detected with `gh release view` and only its assets are
  replaced. Alternative: a third-party release action, avoided to keep the
  workflow on first-party tooling.
- **Documentation**: update release guidance (`README.md` and
  `docs/shared/project/release-checklist.md`) to describe the tag command,
  workflow gates, and published asset set.

## Risks / Trade-offs

- **QEMU arm64 lighthouse build is slow and memory-heavy** → Build only the two
  supported architectures in a single job; the workflow mirrors the checked-in
  Dockerfile and Makefile rather than introducing a separate cross-build path.
- **`go install` nfpm adds setup time and depends on the Go module proxy** →
  Pin a concrete nfpm v2 version and keep Go module caching enabled through
  `setup-go`.
- **Re-running can briefly expose partially replaced assets** → Uploading with
  `--clobber` replaces assets individually after all builds succeed; the
  release is never created or modified when an earlier step fails.
- **Workflow behavior is not exercised by local Go tests** → Keep steps thin
  wrappers over existing Makefile targets and the smoke script; document manual
  validation on a tag and verify the YAML and release assets after first run.
- **Tag can point at a commit whose `VERSION` differs from the tag** → The early
  version check fails the job before any build or publication.
