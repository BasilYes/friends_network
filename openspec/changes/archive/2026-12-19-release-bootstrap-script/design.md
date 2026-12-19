# Design

## Context

`make lighthouse-image` already produces loadable per-architecture Docker
archives at `dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar`. The
release wrapper in `make dist-lighthouse` currently repackages each archive in
`dist/friendsnet-lighthouse-linux-<arch>.tar.gz` together with compose files
and docs, and the release workflow publishes only those `.tar.gz` bundles. The
requirement changes are in `proposal.md` and the delta specs; this document
covers the technical approach.

## Goals / Non-Goals

**Goals:**
- Publish the raw per-architecture Lighthouse Docker image archives directly as
  release assets.
- Provide `get-friendsnet.sh` at the repository root to select a distribution
  shape, fetch the latest GitHub release files into the current directory, and
  print startup instructions.
- Keep packaging/versioning behavior stable (`friendsnet/fnl:latest`, version
  stamped only inside binaries/image, versionless asset filenames).
- Keep tests hermetic using temporary directories and stub commands.

**Non-Goals:**
- Any change to `fnd`, `fn`, `fnl` runtime behavior, APIs, state, or schema.
- Publishing compose files, environment examples, or docs as release assets; the
  bootstrap script fetches compose files from the release tag's repository
  source.
- Installing components, invoking `systemctl`, `sudo`, or Docker from the
  bootstrap script.
- Publishing container images to a registry.

## Decisions

### Build output: raw Lighthouse archives at `dist/` root

`make lighthouse-image` remains the image builder and keeps producing
`dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar`. `make dist-lighthouse`
stops creating bundle directories, docs copies, env renderings, checksums, and
`.tar.gz` wrappers. Instead it removes stale `dist/friendsnet-lighthouse-linux-*`
bundle paths and copies each raw image archive to
`dist/friendsnet-lighthouse-linux-<arch>.tar`, the stable release asset path.

Rationale: mirrors the stable root-level naming of `dist/friendsnet-linux-*`
artifacts, keeps `make lighthouse-image` consumers working, and gives the
release workflow raw archives to attach directly. `make dist` already leaves
lighthouse artifacts alone, so the raw names coexist with binary artifacts.

Alternative considered: dropping `dist-lighthouse` and uploading
`dist/lighthouse/...` directly. Retaining `dist-lighthouse` keeps the existing
build entry point and isolates the `dist/lighthouse` working directory.

### Release workflow asset set

`.github/workflows/release.yml` stages
`dist/friendsnet-lighthouse-linux-amd64.tar` and
`dist/friendsnet-lighthouse-linux-arm64.tar` instead of the `.tar.gz` bundles.
The release-wide `SHA256SUMS` lists the binary tarballs, both raw Lighthouse
archives, and the `.deb`/`.rpm` packages. Compose/environment files are not
release assets.

### Bootstrap script interface and network flow

`get-friendsnet.sh` is a POSIX `/bin/sh` script (`set -eu`) using the same
style as `deploy/install.sh`. Usage:

```sh
./get-friendsnet.sh [--arch amd64|arm64] [systemd|lighthouse-docker]
./get-friendsnet.sh -h
```

- Selections are `systemd` and `lighthouse-docker`; with no selection on a
  terminal the script presents an interactive numbered menu. With no selection
  off a terminal it fails with an actionable error and downloads nothing.
- Architecture defaults from `uname -m`: `x86_64` → `amd64`,
  `aarch64`/`arm64` → `arm64`. `--arch` overrides detection; unsupported values
  fail before any download.
- Repository coordinates are fixed to `basilyes/friends_network` (matching the
  Go module path); no repository configuration is required from the operator.
- Latest release resolution uses
  `https://api.github.com/repos/basilyes/friends_network/releases/latest` and
  parses `tag_name`. Asset URLs are
  `https://github.com/basilyes/friends_network/releases/download/<tag>/<asset>`.
  Compose files use raw GitHub URLs at the same tag:
  `https://raw.githubusercontent.com/basilyes/friends_network/<tag>/deploy/compose/lighthouse.yml`
  and `.../lighthouse.env.example`.
- Downloading uses `curl -fsSL` when available, falling back to `wget -qO`;
  missing downloader, HTTP error, or empty response exits non-zero with an
  actionable message.
- All downloads go to a `mktemp -d` work directory with a cleanup trap. The
  release `SHA256SUMS` is downloaded into that work directory and the relevant
  asset digest is compared with `sha256sum` before anything is placed in the
  current directory. Compose/env files are written from the repo source after a
  successful fetch.
- After verification, files are copied/moved into the current directory using
  small temporary destination files followed by atomic `mv` where practical.
  Failures before that point leave the current directory unchanged.
- The script never invokes `install.sh`, `systemctl`, `loginctl`, `sudo`, or
  `docker`; it only writes files and prints instructions.

### Staging layouts and instructions

**`systemd`:** download and verify `friendsnet-linux-<arch>.tar.gz`; extract in
the temporary work directory (the archive has the
`friendsnet-linux-<arch>/` top-level directory); verify expected entries
(`fnd`, `fn`, `fnl`, `install.sh`, `systemd/`); place those entries flat in the
current directory, replacing same-named files and preserving executable modes.
The downloaded `.tar.gz` is not left in the current directory. Printed steps
cover `./install.sh` component selection/positional invocation, `fnd init`, and
starting the installed user unit(s).

**`lighthouse-docker`:** download and verify
`friendsnet-lighthouse-linux-<arch>.tar`; fetch `lighthouse.yml` and
`lighthouse.env.example` from the tagged source; place them as
`friendsnet-lighthouse-linux-<arch>.tar`, `compose.yml`, and
`lighthouse.env.example` in the current directory. Printed steps cover
`docker load -i friendsnet-lighthouse-linux-<arch>.tar`, copying the env example
to `.env` and setting `FNL_PUBLIC_HOST`/ports, `docker compose up -d`,
`docker compose exec lighthouse fnl claim code`, and
`docker compose exec lighthouse fnl health`.

### Documentation and tests

Update `README.md`, `docs/user/getting-started.md`,
`docs/units/fnl/deploy-docker.md`, `docs/shared/project/release-checklist.md`,
and `AGENTS.md` to describe raw archives and `get-friendsnet.sh`. Add
`scripts/test-get-friendsnet.sh` in the style of `scripts/test-installer.sh`:
temporary cwd and work directories, stubbed `curl`/`wget`/`uname` and
side-effect logging stubs for `systemctl`, `docker`, and `sudo`, fixture
release assets with valid `SHA256SUMS` and an intentionally bad checksum case,
and a python3 pty test for the interactive menu. Exercise both shapes, both
architecture mappings, explicit override, failure paths, and flat layout.
Add a `make test-bootstrap` (or include in existing test flow as appropriate)
target if consistent with existing Makefile script targets.

### Version bump

Distribution/tooling feature only; no program behavior change. Bump `VERSION`
from `3.0.4` to `3.1.0` (minor, resetting patch).

## Risks / Trade-offs

- **Unauthenticated GitHub API rate limits** → latest lookup needs one API call
  per run; failures print the GitHub error/rate-limit response and downloads do
  not proceed. `releases/latest/download/...` cannot supply the tag needed for
  raw repo files, so the API call is retained.
- **Compose/env not covered by release checksums** → they are fetched from the
  pinned release tag's repository source; only release assets use
  `SHA256SUMS`. This is the explicitly chosen distribution model.
- **Flat extraction can overwrite same-named files in the current directory** →
  only known release filenames are replaced, unrelated files are untouched, and
  documentation/instructions direct operators to run in a dedicated directory.
  All downloads are verified before writes begin.
- **Old `.tar.gz` Lighthouse bundle URLs disappear** → docs and release
  checklist are updated in the same change, and the new bootstrap script is the
  recommended path. This is a distribution-only change, hence the minor bump.
- **Missing tooling on host** → script reports missing downloader, `tar`, or
  `sha256sum` instead of partially staging files.

## Migration Plan

1. Merge/implement with `VERSION` at `3.1.0`.
2. Tag `v3.1.0`; the release workflow publishes raw Lighthouse `.tar` archives
   with updated `SHA256SUMS` and no `.tar.gz` Lighthouse bundles.
3. Operators run `./get-friendsnet.sh` and choose the desired shape; existing
   extracted installs and Docker volumes remain compatible because binaries and
   image contents are unchanged.

Rollback is reverting the repository changes and publishing a tag from the
previous commit; no state or database migration is involved.
