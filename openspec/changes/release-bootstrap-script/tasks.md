# Tasks

## 1. Build and release artifacts

- [x] 1.1 Update `Makefile` so `make dist-lighthouse` removes stale `friendsnet-lighthouse-linux-*` bundle paths and copies each raw `dist/lighthouse/friendsnet-lighthouse-linux-<arch>.tar` to `dist/friendsnet-lighthouse-linux-<arch>.tar` with no `.tar.gz` wrapper, and verify the target's dry-run/results show raw archives only while `lighthouse-image` and `dist` isolation remain unchanged.
- [x] 1.2 Update `.github/workflows/release.yml` staging and `SHA256SUMS` lists to upload `dist/friendsnet-lighthouse-linux-amd64.tar` and `dist/friendsnet-lighthouse-linux-arm64.tar` instead of `.tar.gz` bundles, and verify the workflow contains no Lighthouse `.tar.gz` asset names.
- [x] 1.3 Update `docs/units/fnl/deploy-docker.md`, `docs/shared/project/release-checklist.md`, and the release artifact mentions in `README.md` and `AGENTS.md` to describe raw Lighthouse image archives and the required checksum list, and verify `go test ./docs` passes with no stale `friendsnet-lighthouse-linux-<arch>.tar.gz` references.

## 2. Bootstrap script

- [x] 2.1 Implement executable root `get-friendsnet.sh` with `systemd` and `lighthouse-docker` selection, terminal menu and non-terminal failure without arguments, `--arch` detection/override/validation, latest GitHub release tag lookup, verified downloads via release `SHA256SUMS`, flat staging into the current directory, compose/env fetch from the release tag's repository source, printed startup instructions, and no `install.sh`/systemctl/sudo/docker invocation; verify with `sh -n get-friendsnet.sh` and targeted temporary-directory runs.
- [x] 2.2 Add `scripts/test-get-friendsnet.sh` using temporary directories and stubbed network/tool commands to verify both download layouts, checksum and download failures leaving no unverified destination files, non-terminal no-selection failure, architecture mapping/override/unsupported handling, interactive menu via pty, and absence of systemd/Docker/sudo side effects; verify `./scripts/test-get-friendsnet.sh` passes.
- [x] 2.3 Add a `test-bootstrap` Makefile target for the new script test and document bootstrap usage/start instructions in `docs/user/getting-started.md` and `README.md`, and verify `make test-bootstrap` passes and `go test ./docs` passes.

## 3. Version and verification

- [x] 3.1 Update root `VERSION` from `3.0.4` to `3.1.0` for this distribution/tooling feature and verify `go test ./internal/version -count=1` passes.
- [x] 3.2 Run the full verification set: `go test ./... -count=1`, `go vet ./...`, `scripts/smoke.sh`, `scripts/test-installer.sh`, `scripts/test-get-friendsnet.sh`, and `go test ./docs`; confirm `make dist` still produces binary bundles and `make dist-lighthouse` produces only raw Lighthouse image archives (or verify its expanded commands when Docker is unavailable).

## Workflow follow-up

- Archive the change only after the user explicitly agrees and verification passes.
