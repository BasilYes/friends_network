# release-bootstrap Specification

## Purpose

Defines how an operator bootstraps friendsnet from the latest GitHub release
into the current directory by selecting an installation shape and following the
printed startup instructions.

## Requirements

### Requirement: Installation shape selection

The project-root `get-friendsnet.sh` script SHALL let the operator select either
`Systemd install` or `Lighthouse Docker`. With no selection arguments on a
terminal it SHALL present an interactive menu; without arguments off a terminal
it MUST fail without downloading files. Positional or option-based selection
MUST work non-interactively.

#### Scenario: Interactive selection

- **WHEN** the operator runs `get-friendsnet.sh` with no arguments on a terminal
- **THEN** it offers the Systemd and Lighthouse Docker choices and proceeds with the selected choice

#### Scenario: Non-interactive selection

- **WHEN** the operator runs `get-friendsnet.sh` with the Systemd or Lighthouse Docker selection argument
- **THEN** it skips the menu and provisions the selected shape without prompting

#### Scenario: Missing selection off a terminal

- **WHEN** `get-friendsnet.sh` runs with no selection arguments without a terminal
- **THEN** it exits non-zero with an actionable error and downloads nothing

### Requirement: Architecture detection

The script SHALL target the host architecture by mapping `x86_64` to `amd64`
and `aarch64`/`arm64` to `arm64`, SHALL accept an explicit architecture
override, and SHALL reject unsupported architectures with an actionable error
before downloading files.

#### Scenario: Supported host is detected

- **WHEN** the script runs on an `x86_64` or `aarch64` host without an override
- **THEN** it selects the matching `amd64` or `arm64` release asset

#### Scenario: Override wins

- **WHEN** the operator passes an explicit architecture override
- **THEN** it uses that architecture regardless of host detection

#### Scenario: Unsupported architecture fails

- **WHEN** the host architecture is unsupported and no valid override is given
- **THEN** the script exits non-zero and creates no files

### Requirement: Latest GitHub release download and verification

The script SHALL resolve the latest non-prerelease GitHub release for the
project repository, download the selected release assets into the current
directory, and verify downloaded release assets against the release-wide
`SHA256SUMS` before placing them in the destination. A download or checksum
failure MUST exit non-zero and MUST NOT leave an unverified release asset at
the destination path.

#### Scenario: Latest release is resolved

- **WHEN** the operator selects an installation shape
- **THEN** the script queries the repository's latest release and uses that release's tag and assets

#### Scenario: Checksum mismatch aborts

- **WHEN** a downloaded release asset does not match its `SHA256SUMS` entry
- **THEN** the script exits non-zero, reports the failed asset, and leaves no unverified asset in the destination

#### Scenario: Download failure aborts

- **WHEN** the release lookup or an asset download fails
- **THEN** the script exits non-zero with an actionable error and does not print success instructions

### Requirement: Systemd download layout

For the Systemd choice the script SHALL download the
`friendsnet-linux-<arch>.tar.gz` release bundle, verify it, and extract its
contents flat into the current directory so `fnd`, `fn`, `fnl`, `install.sh`,
and the `systemd/` unit templates are present there. It SHALL NOT install,
enable, start, or require root on systemd.

#### Scenario: Systemd files are staged flat

- **WHEN** the operator chooses Systemd install on an `amd64` host
- **THEN** the current directory contains `fnd`, `fn`, `fnl`, `install.sh`, and `systemd/`, and the script ran no installer or `systemctl` command

#### Scenario: Systemd instructions are printed

- **WHEN** the Systemd download completes
- **THEN** the script prints next steps covering `./install.sh` component selection, provider initialization, and starting the installed units

### Requirement: Lighthouse Docker download layout

For the Lighthouse Docker choice the script SHALL download and verify the raw
`friendsnet-lighthouse-linux-<arch>.tar` image archive into the current
directory, and SHALL fetch `compose.yml` and `lighthouse.env.example` from the
same release tag's repository source so the current directory contains the
image archive, compose file, and environment example without any nested
release archive.

#### Scenario: Lighthouse Docker files are staged

- **WHEN** the operator chooses Lighthouse Docker on an `arm64` host
- **THEN** the current directory contains `friendsnet-lighthouse-linux-arm64.tar`, `compose.yml`, and `lighthouse.env.example`

#### Scenario: Compose files match the release source

- **WHEN** the compose file and environment example are fetched
- **THEN** they come from the resolved release tag's `deploy/compose/lighthouse.yml` and `deploy/compose/lighthouse.env.example` paths

#### Scenario: Lighthouse instructions are printed

- **WHEN** the Lighthouse Docker download completes
- **THEN** the script prints next steps covering `docker load -i`, copying the environment example to `.env`, editing `FNL_PUBLIC_HOST`, `docker compose up -d`, minting a claim code, and checking health

### Requirement: Bootstrap regression coverage

The repository SHALL include a regression test for `get-friendsnet.sh` that
runs against temporary working directories with stubbed network and system
tools, exercising both download shapes, non-interactive selection, architecture
handling, checksum failure, and absence of systemd or Docker side effects.

#### Scenario: Test runs without host side effects

- **WHEN** the bootstrap regression test runs
- **THEN** it uses temporary directories and stubs network calls and asserts no `systemctl`, `docker`, or `sudo` command is invoked by the bootstrap script
