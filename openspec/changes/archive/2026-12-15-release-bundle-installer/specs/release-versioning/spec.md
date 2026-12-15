# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
