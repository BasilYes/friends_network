# Tasks

## 1. Workflow pin fix

- [x] 1.1 Change the nFPM pin in `.github/workflows/release.yml` from `v2.49.2` to `v2.48.0`; verify with local Go 1.27.3 and `GOTOOLCHAIN=local` that `GOBIN=<temp dir> go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0` succeeds and `make deb rpm` with that binary creates all four `.deb`/`.rpm` packages.

## 2. Version bump

- [x] 2.1 Update root `VERSION` from `3.0.3` to `3.0.4`; verify the version format test passes and `make install-check` reports `3.0.4` for `fnd`, `fn`, and `fnl`.

## 3. Verification

- [x] 3.1 Run `go test ./...`, `go vet ./...`, `./scripts/smoke.sh`, and `openspec validate pin-nfpm-v2-48 --strict`; confirm all pass.

## Workflow follow-up

- Archive `pin-nfpm-v2-48` after verification, commit the archive updates, and create local tag `v3.0.4` on the archive commit per `AGENTS.md`; do not push the tag.
