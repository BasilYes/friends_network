# Tasks

## 1. Packaging and workflow fix

- [x] 1.1 Add `expand: true` to each of the three `contents` entries in `packaging/nfpm.yaml`; verify with pinned nfpm v2.49.2 (installed into a temporary `GOBIN` if not present) after `make dist` that `make deb rpm` exits 0 and creates `dist/friendsnet-linux-{amd64,arm64}.deb` and `.rpm`.
- [x] 1.2 Update the actions in `.github/workflows/release.yml` to Node 24 majors: `actions/checkout@v7`, `actions/setup-go@v7`, `docker/setup-qemu-action@v4`, and `docker/setup-buildx-action@v4`; verify the workflow YAML parses and contains those versions.

## 2. Version bump

- [x] 2.1 Update root `VERSION` from `3.0.2` to `3.0.3`; verify the version format test passes and `make install-check` reports `3.0.3` for `fnd`, `fn`, and `fnl`.

## 3. Verification

- [x] 3.1 Run `go test ./...`, `go vet ./...`, `./scripts/smoke.sh`, and `openspec validate fix-release-packaging --strict`; confirm all pass.

## Workflow follow-up

- Archive `fix-release-packaging` after verification, commit the archive/spec updates, and create local tag `v3.0.3` on the archive commit per `AGENTS.md`; do not push the tag.
