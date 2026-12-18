# Tasks

## 1. Release workflow

- [ ] 1.1 Create `.github/workflows/release.yml` with a single `ubuntu-latest` job triggered by pushed `v*` tags, `permissions: contents: write`, checkout, Go setup from `go.mod`, and an early step that fails unless `${GITHUB_REF_NAME}` equals `v$(cat VERSION)`; verify the YAML is valid and a local shell check of the version comparison rejects a mismatched tag value.
- [ ] 1.2 Add `docker/setup-qemu-action`, `docker/setup-buildx-action`, and a pinned `nfpm` installation via `go install github.com/goreleaser/nfpm/v2/cmd/nfpm@<version>` so `linux/arm64` lighthouse images and deb/rpm packages can be built; verify the workflow references the pinned version and QEMU/buildx setup precedes the lighthouse build.
- [ ] 1.3 Add the release gate steps `go test ./...`, `go vet ./...`, and `scripts/smoke.sh` before any build step; verify the workflow ordering places all three gates between setup and artifact building.
- [ ] 1.4 Add artifact build steps running `make dist`, `make dist-lighthouse`, and `make deb rpm` in that order; verify each target runs after the gates and that built paths match the documented stable artifact names.
- [ ] 1.5 Add a staging step that copies only the binary tarballs, lighthouse tarballs, and `.deb`/`.rpm` files into a temporary directory and generates a combined `SHA256SUMS` there; verify by simulating the staging with existing `dist/` outputs that `sha256sum -c SHA256SUMS` succeeds for every staged file.
- [ ] 1.6 Add the publication step using `gh` with `GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}` to create a non-draft release named after the tag with generated notes when absent and upload staged assets with `--clobber`; verify the script branches correctly for a missing release versus an existing release and never runs before successful builds and checksums.

## 2. Documentation and version

- [ ] 2.1 Document the tag-based release flow in `README.md` and `docs/shared/project/release-checklist.md`, covering the `v*` tag requirement, `VERSION` match check, gates, artifact set, checksum asset, and re-run asset replacement; verify `go test ./docs` passes and the documented tag example matches the workflow trigger.
- [ ] 2.2 Update the root `VERSION` file from `3.0.1` to `3.0.2` for this tooling patch bump and verify the version format test and stamped builds report `3.0.2` (`go test ./...` and `make install-check`).

## 3. Verification

- [ ] 3.1 Verify every scenario in `specs/release-automation/spec.md` is covered by the workflow and docs, confirm the workflow YAML parses with an available YAML parser, and run `go test ./...`, `go vet ./...`, and `scripts/smoke.sh` successfully.

## Workflow follow-up

- Archive the change after verification and commit the archive.
