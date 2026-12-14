# Tasks

## 1. Version source and bump workflow

- [x] 1.1 Add a root `VERSION` file containing `1.0.0`; change the Makefile to read `VERSION ?= $(shell cat VERSION)` while keeping ldflags stamping and env override; verify `make build` then `./bin/fnd version`, `./bin/fn version`, and `./bin/fnl version` each report `1.0.0`.
- [x] 1.2 Add a Go test that validates `VERSION` matches `MAJOR.MINOR.PATCH` with non-negative integers; verify the test passes and fails if given an invalid value.
- [x] 1.3 Document the semver bump policy and per-change requirement in `openspec/config.yaml` artifact rules and `AGENTS.md` (breaking -> major, feature -> minor, fix/docs/tooling -> patch); verify `openspec validate semver-release-versioning` passes and the rules are present.

## 2. Stable binary and package artifact names

- [x] 2.1 Update the Makefile `dist` target to emit `dist/friendsnet-linux-<arch>/` and `dist/friendsnet-linux-<arch>.tar.gz`, replace stable outputs on rebuild, and write `SHA256SUMS` for those tarballs; verify with `make dist` that no version-named files are produced and `sha256sum -c SHA256SUMS` passes inside `dist/`.
- [x] 2.2 Update the deb/rpm target and nfpm invocation so output files are `dist/friendsnet-linux-<arch>.deb` / `.rpm` while package metadata keeps `${VERSION}`; verify with `make -n deb rpm` and, when `nfpm` is installed, inspect generated metadata version.
- [x] 2.3 Update binary/package naming references in `docs/shared/project/release-checklist.md` and `docs/units/fn/setup.md`, including cleanup behavior; verify `go test ./docs` passes.

## 3. Latest lighthouse image tag and stable bundle names

- [x] 3.1 Update `lighthouse-image` and `dist-lighthouse` in the Makefile to tag `friendsnet/fnl:latest`, use `dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar`, and produce `dist/friendsnet-lighthouse-linux-<arch>/` with `dist/friendsnet-lighthouse-linux-<arch>.tar.gz`; verify `make -n lighthouse-image dist-lighthouse` shows the stable names and `FNL_IMAGE=friendsnet/fnl:latest`.
- [x] 3.2 Update `deploy/compose/lighthouse.yml`, `docs/units/fnl/deploy-docker.md`, and the lighthouse bundle lines in `docs/shared/project/release-checklist.md` to the stable archive/bundle names and `latest` tag; verify `go test ./docs` passes and no stale `friendsnet-lighthouse-<version>` or `<new-version>` references remain.
- [x] 3.3 When Docker is available, run `make dist-lighthouse`, inspect the bundle and `lighthouse.env.example` for `FNL_IMAGE=friendsnet/fnl:latest`, and confirm `fnl version` in the loaded image reports the `VERSION` value.

## 4. Integration verification

- [x] 4.1 Run `make test`, `go vet ./...`, and `go test ./docs`; all pass with no stale versioned artifact-name references in docs or Makefile.

## Workflow follow-up

- Archive the change after review requirements are satisfied, and verify the archived `release-versioning` spec.
