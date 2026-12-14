# Design

## Context

See proposal.md - Why. Today `Makefile` computes `VERSION` with
`git describe --tags --always --dirty` and falls back to `dev`; no tags exist,
so build metadata is a commit hash. `internal/version.Version` defaults to
`dev` and is overridden through ldflags. Version is embedded in `dist/`
directory names, tarballs, lighthouse archives, bundles, image tags, and nfpm
outputs. Docs instructions and cleanup logic assume versioned names.

## Goals / Non-Goals

**Goals:**

- One committed semantic version source that is visible in every change diff
  and independent of git tags.
- Stable operator-facing artifact paths and filenames; real version still
  observable from binaries, package metadata, OCI labels, and container output.
- Clear, repeatable per-change version bump rules for agents and contributors.

**Non-Goals:**

- Automating semver classification from commits; the change author states the
  bump in the proposal and tasks.
- Reworking the control-plane API version (`apiv1.Version`), database schema
  versions, or Nebula's pinned version.
- Multi-architecture manifest lists or registry publishing; channels remain
  per-host loaded archives tagged `latest`.

## Decisions

- **Root `VERSION` file over git tags.** The Makefile sets
  `VERSION ?= $(shell cat VERSION)` (preserving env override for CI/release
  overrides). Git tags may mirror releases but are not required. Rationale: a
  file is present in every checkout and change diff; tags are absent today and
  hidden from code review.
- **Keep `internal/version.Version = "dev"` default.** The Makefile and
  Dockerfile continue to stamp via ldflags; plain `go build`/`go test` stay
  development builds. Rationale: avoids generated Go code and keeps binary
  behavior predictable.
- **Stable artifact paths.** Binary output becomes
  `dist/friendsnet-linux-<arch>/` and `.tar.gz`; lighthouse archive becomes
  `dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar`; bundle becomes
  `dist/friendsnet-lighthouse-linux-<arch>/` and `.tar.gz`. `make dist` and
  `make dist-lighthouse` remove or overwrite their stable outputs and rewrite
  `SHA256SUMS` without version-glob cleanup.
- **Explicit nfpm target filenames.** Use nfpm's explicit output path to write
  `dist/friendsnet-linux-<arch>.deb` / `.rpm` while metadata `version` remains
  `${VERSION}`. Verify nfpm accepts the explicit path; if nfpm appends its own
  suffix, add a post-build rename in the Makefile target.
- **Docker tag `latest` only.** Buildx uses `-t $(IMAGE_NAME):latest`; the
  bundle env example is written with `FNL_IMAGE=$(IMAGE_NAME):latest`. The
  Dockerfile keeps `ARG VERSION` for the binary stamp and OCI version label.
- **Enforcement.** Add a Go test that reads `VERSION` from the repo root and
  validates the semver shape (and optionally asserts `version.Version` is
  non-empty). Add a rule to `openspec/config.yaml` (proposal and tasks rules)
  and document the bump table in `AGENTS.md`; the checklist records the
  workflow. Full "every change bumped" cannot be mechanically enforced without
  comparing history, so review relies on the workflow rule plus diff visibility.

## Risks / Trade-offs

- [Multiple architecture images share `friendsnet/fnl:latest`; loading both on
  one Docker host makes the last one win] → Document that archives are
  per-architecture and each host loads only its own arch; architecture remains
  in the archive filename.
- [Operators or scripts referencing old `friendsnet-<version>-...` paths break]
  → This is marked breaking in the proposal; update release checklist, setup
  docs, compose comments, and smoke script in the same change. Version remains
  discoverable via `<binary> version`.
- [No filename version signal for release archives] → `SHA256SUMS` and embedded
  binary/pkg/OCI metadata remain; release notes/tag can identify version.
- [Deb/rpm tooling may expect distro-conventional versioned filenames] → Package
  metadata keeps the version for dpkg/rpm resolution; only the file name is
  stable. Verify with `make deb`/`make rpm` if tools are available.

## Migration Plan

No persistent state, wire format, or database migration is required. Rebuild
release artifacts with the new Makefile; replace versioned download/path
references with stable paths and pull/load the `latest` lighthouse tag. Rollback
is restoring the previous Makefile/naming; artifacts are generated and
disposable.
