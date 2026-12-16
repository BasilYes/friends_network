# Tasks

## 1. Locked config update helper

- [ ] 1.1 Add an exclusive advisory lock on `<agent-dir>/config.lock` and an `agentconfig.Update(path, mutate)` reload-modify-save helper; add tests in `internal/agentconfig` proving two stale snapshots updating different fields under the helper both survive.
- [ ] 1.2 Document `config.lock` and the locked-write behavior in `docs/units/fn/state.md`; verify `go test ./docs` passes.

## 2. Daemon reconciliation reload and merge

- [ ] 2.1 Add locked update helpers to `Agent` and change `Agent.Sync` to reload the latest on-disk config at pass start, then merge daemon-owned observations under the lock without resurrecting removed memberships, regressing a newer revision, or dropping provider/membership records added concurrently; surface reload/merge errors in sync results.
- [ ] 2.2 Update existing tests that seed `Agent.Cfg` in memory and call `Sync` to persist first, and add `internal/agent` regression tests for stale-daemon preservation, leave during an in-flight pass, revision monotonicity, and pickup of a membership added on disk; verify `go test ./internal/agent` passes.
- [ ] 2.3 Document the reload/merge rule in `docs/processes/reconciliation.md`; verify `go test ./docs` passes.

## 3. CLI membership updates through the locked path

- [ ] 3.1 Update `Agent.Join` and `Agent.Leave` to reload and merge/remove provider and membership records under the config lock after their apply/disable steps, and update `fn join`, `fn expose add`, and `fn expose rm` config saves to use the locked merge; verify concurrent CLI/daemon changes are preserved in `internal/agent` and `cmd/fn` tests.
- [ ] 3.2 Document in `docs/units/fn/calls/cli.md` that CLI config changes merge with a running daemon while Nebula apply operations remain per-command; verify `go test ./docs` passes.

## 4. Version and integration verification

- [ ] 4.1 Bump `VERSION` from `2.1.0` to `2.1.1` for the fix; verify the version-format test passes.
- [ ] 4.2 Run `make test`, `go vet ./...`, and `scripts/test-installer.sh`; confirm all pass and no unrelated files changed.

## Workflow follow-up

- Archive the change after implementation and verification are complete.
