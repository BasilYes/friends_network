# release-versioning Specification

## Purpose

Defines the project's semantic release version, its bump policy for every
change, and the stable, versionless names used for release artifacts and the
lighthouse container image.

## Requirements

### Requirement: Semantic project version source

The project SHALL keep its release version in a root `VERSION` file using
`MAJOR.MINOR.PATCH` format, initialized to `1.0.0` as the current MVP baseline.
Builds SHALL stamp that version into `fnd`, `fn`, and `fnl`.

#### Scenario: Binaries report the file version

- **WHEN** the binaries are built from a tree whose `VERSION` file contains
  `1.0.0`
- **THEN** `fnd version`, `fn version`, and `fnl version` each report `1.0.0`

#### Scenario: Raw build without stamping

- **WHEN** a Go binary is built directly without the Makefile ldflags
- **THEN** it reports the development default instead of a release number

#### Scenario: Invalid version value is rejected

- **WHEN** `VERSION` does not match `MAJOR.MINOR.PATCH` with non-negative
  integers
- **THEN** the version validation test fails

### Requirement: Version bump on every change

Every OpenSpec change SHALL update the root `VERSION` file using semantic
versioning: a breaking change increments major, a new capability or feature
increments minor, and a fix, documentation, or tooling change increments patch.

#### Scenario: Breaking change bumps major

- **WHEN** an implemented change introduces an incompatible behavior
- **THEN** its version update increments the major component and resets minor
  and patch to zero

#### Scenario: Feature change bumps minor

- **WHEN** an implemented change adds a new capability or feature
- **THEN** its version update increments the minor component and resets patch
  to zero

#### Scenario: Fix or tooling change bumps patch

- **WHEN** an implemented change only fixes behavior, updates documentation, or
  changes tooling
- **THEN** its version update increments the patch component

### Requirement: Stable binary and package artifact names

Binary and package release artifacts SHALL use stable filenames without a
version number. They SHALL record the real version inside binaries and package
metadata.

#### Scenario: Binary release files are versionless

- **WHEN** `make dist` runs
- **THEN** it produces `dist/friendsnet-linux-<arch>/` and
  `dist/friendsnet-linux-<arch>.tar.gz` for each architecture, with
  `SHA256SUMS` covering those tarballs

#### Scenario: Package filenames are versionless

- **WHEN** `make deb` or `make rpm` runs
- **THEN** the output filename omits the version while the package metadata
  carries the version from `VERSION`

#### Scenario: Rebuilding replaces previous artifacts

- **WHEN** `make dist` runs again with a newer `VERSION`
- **THEN** the stable paths are replaced rather than accumulating
  version-named artifacts

### Requirement: Latest lighthouse image tag and stable bundle names

The lighthouse container image SHALL be tagged `friendsnet/fnl:latest`, and its
image archive and release asset SHALL use stable filenames without a version
number. The release asset MUST be the raw Docker image archive rather than a
nested `.tar.gz` bundle. The image SHALL continue to report the real release
version.

#### Scenario: Lighthouse image is tagged latest

- **WHEN** `make lighthouse-image` builds an architecture image
- **THEN** the loaded image has tag `friendsnet/fnl:latest`, the archive is `dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar`, and `fnl version` inside the image reports the value from `VERSION`

#### Scenario: Bundle uses stable names and latest tag

- **WHEN** `make dist-lighthouse` runs
- **THEN** it produces the raw `dist/friendsnet-lighthouse-linux-<arch>.tar` for each architecture and no `dist/friendsnet-lighthouse-linux-<arch>.tar.gz` wrapper bundle

#### Scenario: Release archive uses stable names

- **WHEN** the release workflow completes for a tag
- **THEN** the attached Lighthouse image archives use the stable versionless names `friendsnet-lighthouse-linux-amd64.tar` and `friendsnet-lighthouse-linux-arm64.tar`

#### Scenario: Environment example keeps latest tag

- **WHEN** the repository environment example is inspected
- **THEN** it sets `FNL_IMAGE=friendsnet/fnl:latest`

### Requirement: Self-contained binary release bundle

Each `friendsnet-linux-<arch>` directory and tarball SHALL contain the `fnd`,
`fn`, and `fnl` binaries, `install.sh`, and the systemd unit templates. The
extracted installer SHALL locate its assets relative to itself and MUST NOT
depend on a source checkout or the invoking working directory.

#### Scenario: Bundle carries installer and units

- **WHEN** `make dist` produces an architecture bundle
- **THEN** the directory and tarball contain `fnd`, `fn`, `fnl`, `install.sh`,
  and the systemd unit templates

#### Scenario: Installer runs from extracted bundle

- **WHEN** an operator extracts the bundle on a fresh host and runs its
  `install.sh`
- **THEN** the installer resolves binaries and unit templates from the extracted
  bundle without requiring repository files
