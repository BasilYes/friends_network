# Tasks

## 1. `fn` default directory

- [x] 1.1 Change `defaultDir()` in `cmd/fn/main.go` to return `$FN_DIR` when set, else `/var/lib/friendsnet/agent`, and update its `usage()` text to state the new default; verify `go test ./cmd/fn` passes and `fn join`/`status`/`sync`/`leave`/`expose`/`provider`/`daemon` all use the flag default `--dir`.
- [x] 1.2 Update `cmd/fn/main_test.go` to assert the default is `/var/lib/friendsnet/agent` when `FN_DIR` is unset and that `FN_DIR` overrides it; add a guard test verifying the documented CLI default matches the `@DATA_DIR@` directory rendered by `deploy/install.sh`/`deploy/systemd/friendsnet-agent.service.in`; verify `go test ./cmd/fn` passes.
- [x] 1.3 Update `docs/units/fn/calls/cli.md` (default directory paragraph) and `docs/units/fn/setup.md` (install/join directory guidance) to document `$FN_DIR` else `/var/lib/friendsnet/agent` as the `fn` default, noting `fnd`/`fnl` keep their XDG defaults; verify `go test ./docs` passes.

## 2. Nebula template and installer guidance

- [x] 2.1 Remove `ReadWritePaths=@DATA_DIR@/memberships/%i` from `deploy/systemd/friendsnet-nebula@.service.in` while keeping the remaining hardening directives; verify `scripts/test-installer.sh` asserts the rendered Nebula unit has no `ReadWritePaths=` and retains `ProtectSystem=full`, `ProtectHome=true`, `PrivateTmp=true`, capability settings, `RestrictAddressFamilies=`, and `DeviceAllow=/dev/net/tun rw`.
- [x] 2.2 Change the root `fn` phase join guidance in `deploy/install.sh` to `sudo fn join <invite-url>` and update `scripts/test-installer.sh` expectations, including the guide text when systemd is unavailable/fails; verify `scripts/test-installer.sh` passes.
- [x] 2.3 Update any doc statements describing Nebula unit hardening (`docs/units/fn/setup.md`) to match the template without the path-restricted line; verify `go test ./docs` passes.

## 3. Release version and integration check

- [x] 3.1 Bump `VERSION` from `3.0.0` to `3.0.1` (patch: bug fix) and verify the version format test passes via `go test ./...`.
- [x] 3.2 Run `make test` and `make vet`, plus `scripts/test-installer.sh`, and confirm all pass with no unrelated file changes.

## Workflow follow-up

- Archive the change after verification and user approval.
- Note in the release notes that operators who hit `226/NAMESPACE` after join should disable the stale `friendsnet-nebula@<provider>-<network>.service`, remove the CWD-relative `./data/fn`, and re-join with the fixed binary.
