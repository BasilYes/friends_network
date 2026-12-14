# Proposal

## Why

Builds currently derive their version from `git describe --tags --always --dirty`
or fall back to `dev`; with no tags this stamps opaque commit hashes such as
`87f4db2-dirty` into binaries and release artifact names. The project needs a
predictable semantic version that changes with every change, and stable release
artifact names that operators can reference without tracking version numbers.

## What Changes

- Establish a root `VERSION` file as the source of truth, starting at `1.0.0`
  for the current MVP baseline. The Makefile reads it instead of `git describe`;
  binaries continue to report the stamped version through `<binary> version`.
- Adopt `MAJOR.MINOR.PATCH` semantic versioning and require every OpenSpec
  change to update `VERSION`: breaking change -> major, new capability or
  feature -> minor, fix/docs/tooling -> patch.
- **BREAKING** Remove the version number from release artifact filenames:
  binary release directories/tarballs, lighthouse image archives, lighthouse
  bundles, and deb/rpm filenames use stable names. Package/dpkg/rpm metadata,
  binary output, and container OCI version labels still carry the real version.
- **BREAKING** Publish the lighthouse container image only as
  `friendsnet/fnl:latest` and point the bundled environment example and compose
  setup at that tag.
- Simplify artifact cleanup for stable filenames, update the release checklist
  and operator documentation, and codify the version-bump rule in project
  workflow guidance (`openspec/config.yaml` and `AGENTS.md`).

## Capabilities

### New Capabilities

- `release-versioning`: Semantic project version source and bump policy, plus
  stable versionless names for released binary, package, and lighthouse
  artifacts with a `latest` container tag.

### Modified Capabilities

<!-- Existing capabilities keep their requirements; the new release-versioning
     capability owns the artifact naming and container tag behavior. -->

## Impact

- `VERSION` (new), `Makefile`, `internal/version`, `packaging/nfpm.yaml`,
  `deploy/docker/Dockerfile.fnl`, `deploy/compose/lighthouse.env.example`,
  `deploy/compose/lighthouse.yml`, `scripts/smoke-lighthouse-image.sh`.
- Documentation: `docs/shared/project/release-checklist.md`,
  `docs/units/fn/setup.md`, `docs/units/fnl/deploy-docker.md`, and
  `AGENTS.md`.
- Tooling/workflow: `openspec/config.yaml` rules and tests for semver
  validation and release artifact naming. No wire API, database schema, or
  provider state changes.
