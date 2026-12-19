# Spec Delta

## MODIFIED Requirements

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
