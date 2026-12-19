# release-automation Specification

## Purpose

Defines how a pushed release tag automatically verifies the repository, builds the project's binary, lighthouse, and package artifacts, checksums them, and publishes them as a GitHub Release.

## Requirements

### Requirement: Tag push triggers release verification

Pushing a tag matching `v*` SHALL start the release workflow. Before building artifacts, the workflow SHALL verify that the tag equals `v` followed by the exact contents of the root `VERSION` file. A mismatch MUST fail the workflow without creating or updating a GitHub Release.

#### Scenario: Matching tag proceeds

- **WHEN** a `v`-prefixed tag equal to `v$(cat VERSION)` is pushed
- **THEN** the workflow passes the version check and continues to the release gates

#### Scenario: Mismatched tag fails

- **WHEN** a `v`-prefixed tag differs from `v$(cat VERSION)` is pushed
- **THEN** the workflow fails before building or publishing and no release is created or updated

#### Scenario: Non-release tag is ignored

- **WHEN** a tag that does not match `v*` is pushed
- **THEN** the release workflow is not triggered

### Requirement: Automated release gates

Before building or publishing artifacts, the workflow SHALL run `go test ./...`, `go vet ./...`, and `scripts/smoke.sh`. Any failing gate MUST stop the workflow without publishing or modifying a GitHub Release.

#### Scenario: All gates pass

- **WHEN** the tagged commit passes the test suite, vet, and smoke script
- **THEN** artifact building begins

#### Scenario: A gate fails

- **WHEN** any of the three gates fails
- **THEN** the workflow stops and no GitHub Release is created or updated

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

### Requirement: GitHub Release publication

On success, the workflow SHALL publish a non-draft GitHub Release named after the pushed tag with automatically generated release notes and all release artifacts attached. It MUST publish only after every build and checksum step succeeds and SHALL use the repository token with `contents: write`. Re-running the workflow for an existing tag SHALL update that release's assets instead of failing.

#### Scenario: New tag publishes a release

- **WHEN** all workflow steps succeed for a new tag
- **THEN** a non-draft release named after the tag is published with generated notes and all artifacts attached

#### Scenario: Re-run replaces existing assets

- **WHEN** the workflow is re-run for a tag whose release already exists
- **THEN** the existing release is updated, its assets are replaced, and the workflow succeeds

#### Scenario: Build failure does not publish

- **WHEN** an artifact build or checksum step fails after the gates pass
- **THEN** no release is created or modified
