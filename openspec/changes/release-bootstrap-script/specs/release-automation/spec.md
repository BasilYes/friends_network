# Spec Delta

## MODIFIED Requirements

### Requirement: Release artifact set

The workflow SHALL produce the stable, versionless Linux artifacts for `amd64`
and `arm64`: the binary bundle tarballs from `make dist`, the raw Lighthouse
image archives from `make dist-lighthouse`, and the `.deb` and `.rpm` packages
from `make deb rpm`. It SHALL attach those archives and package files to the
GitHub Release.

#### Scenario: Binary bundles are attached

- **WHEN** the release workflow completes for a tag
- **THEN** the release includes `friendsnet-linux-amd64.tar.gz` and `friendsnet-linux-arm64.tar.gz`

#### Scenario: Lighthouse bundles are attached

- **WHEN** the release workflow completes for a tag
- **THEN** the release includes `friendsnet-lighthouse-linux-amd64.tar` and `friendsnet-lighthouse-linux-arm64.tar` and no `.tar.gz` Lighthouse bundle

#### Scenario: Packages are attached

- **WHEN** the release workflow completes for a tag
- **THEN** the release includes `friendsnet-linux-amd64.deb`, `friendsnet-linux-arm64.deb`, `friendsnet-linux-amd64.rpm`, and `friendsnet-linux-arm64.rpm`

### Requirement: Release-wide checksums

The workflow SHALL attach a `SHA256SUMS` file to the release listing the SHA-256
digest of every other uploaded artifact file. Running `sha256sum -c SHA256SUMS`
in a directory containing all downloaded release assets MUST succeed.

#### Scenario: Checksums cover every asset

- **WHEN** the release assets are downloaded together
- **THEN** `SHA256SUMS` lists every attached binary bundle, raw Lighthouse image archive, and package file

#### Scenario: Checksum verification succeeds

- **WHEN** an operator runs `sha256sum -c SHA256SUMS` against the downloaded assets
- **THEN** every listed file verifies successfully
