# Tasks

## 1. Locked config update helper

- [x] 1.1 Add an exclusive advisory lock on `<agent-dir>/config.lock` and an `agentconfig.Update(path, mutate)` reload-modify-save helper; add tests in `internal/agentconfig` proving two stale snapshots updating different fields under the helper both survive.
- [x] 1.2 Document `config.lock` and the locked-write behavior in `docs/units/fn/state.md`; verify `go test ./docs` passes.

## 2. Daemon reconciliation reload and merge

- [x] 2.1 Add locked update helpers to `Agent` and change `Agent.Sync` to reload the latest on-disk config at pass start, then merge daemon-owned observations under the lock without resurrecting removed memberships, regressing a newer revision, or dropping provider/membership records added concurrently; surface reload/merge errors in sync results.
- [x] 2.2 Update existing tests that seed `Agent.Cfg` in memory and call `Sync` to persist first, and add `internal/agent` regression tests for stale-daemon preservation, leave during an in-flight pass, revision monotonicity, and pickup of a membership added on disk; verify `go test ./internal/agent` passes.
- [x] 2.3 Document the reload/merge rule in `docs/processes/reconciliation.md`; verify `go test ./docs` passes.

## 3. CLI membership updates through the locked path

- [x] 3.1 Update `Agent.Join` and `Agent.Leave` to reload and merge/remove provider and membership records under the config lock after their apply/disable steps, and update `fn join`, `fn expose add`, and `fn expose rm` config saves to use the locked merge; verify concurrent CLI/daemon changes are preserved in `internal/agent` and `cmd/fn` tests.
- [x] 3.2 Document in `docs/units/fn/calls/cli.md` that CLI config changes merge with a running daemon while Nebula apply operations remain per-command; verify `go test ./docs` passes.

## 4. Version and integration verification

- [x] 4.1 Bump `VERSION` from `2.1.0` to `2.1.1` for the fix; verify the version-format test passes.
- [x] 4.2 Run `make test`, `go vet ./...`, and `scripts/test-installer.sh`; confirm all pass and no unrelated files changed.

## 5. Verification follow-up fixes

- [x] 5.1 Lock `LoadOrCreate`/`Agent.Open` load-or-create under `config.lock` using an internal unlocked helper shared with `Update`; add a concurrent first-open vs `Update` regression test and verify with `-race`.
- [x] 5.2 Add `UpdateExposure` locked reload-modify-save using `expose.lock`; route `AddExposure`, `RemoveExposure`, and `cmd/fn expose add/rm` through it; document `expose.lock`; add concurrent expose tests proving additions for different memberships both survive.
- [x] 5.3 Reject duplicate non-empty TUN names in `agentconfig.Validate`; make `Join` revalidate duplicates and conflicts against fresh config under the lock and retry with the next free TUN/re-apply on collision; add a concurrent joins regression test proving distinct rendered and persisted TUNs.
- [x] 5.4 Document `Config.Save`, `Agent.Save`, and `SaveExposure` as unlocked snapshot-only helpers; ensure no production path calls unlocked full-file saves; keep docs, spec, and design coherent.
- [x] 5.5 Re-run `make test`, `go vet ./...`, `scripts/test-installer.sh`, and focused `-race` concurrency tests; confirm all pass and only related files changed.

## Workflow follow-up

- Archive the change after implementation and verification are complete.
