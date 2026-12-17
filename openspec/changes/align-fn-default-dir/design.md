# Design

## Context

See proposal.md — Why. The release installer renders the privileged system units
with `@DATA_DIR@` hard-coded to `/var/lib/friendsnet/agent` (agent `ExecStart`
and Nebula `ExecStart`/`ReadWritePaths`). The `fn` CLI currently defaults to
`$FN_DIR` or `./data/fn` (`cmd/fn/main.go`), so a join from an arbitrary working
directory enables a unit whose config path does not exist and whose
`ReadWritePaths=` makes systemd fail namespace setup with `226/NAMESPACE`.

`fnd` and `fnl` already resolve defaults through `internal/localpath.DefaultDir`
with the same precedence as the installer's `default_provider_dir` /
`default_lighthouse_dir` helpers (`$FND_DIR`/`$FNL_DIR`, then
`$XDG_DATA_HOME/friendsnet/<component>`, then `$HOME/.local/share/...`, then
`./data/<component>`). They need no change.

## Goals / Non-Goals

**Goals:**
- Every `fn` subcommand defaults to the directory the installed system units use.
- Wrong or missing membership paths fail with an actionable Nebula error instead
  of a confusing mount-namespacing exit.
- Tests and docs cover the default and guidance.

**Non-Goals:**
- No change to `fnd`/`fnl` path resolution or their installer helpers.
- No automatic detection of a unit's `--dir` or a config file that overrides the
  unit data directory; users with custom `FN_DIR`/`--dir` still manage matching
  guardrail commands and units themselves.
- No migration of data already written to `./data/fn`.

## Decisions

- **Single fixed default constant for `fn`.** `defaultDir()` returns `$FN_DIR`
  when set, else `/var/lib/friendsnet/agent`. No euid branch: all `fn` commands
  share one default, matching the installed agent unit, and non-root misuse
  fails on permissions rather than silently creating `./data/fn` and enabling a
  unit against a different directory. Alternative considered: euid-based default
  (`root` → `/var/lib`, else `./data/fn`); rejected because it makes the CLI's
  target directory depend on who runs it and still leaves the documented
  `sudo fn join` path dependent on privilege detection.
- **Keep flag precedence `--dir` > `$FN_DIR` > default.** Existing environment
  overrides used by tests and custom deployments remain intact; all e2e/smoke
  harnesses already pass `--dir`.
- **Remove `ReadWritePaths=@DATA_DIR@/memberships/%i` from the Nebula template.**
  `ProtectSystem=full` only remounts `/usr`, `/boot`, `/efi`, and `/etc`
  read-only, so `/var/lib/friendsnet/agent/...` is already writable in the
  unit's namespace. The directive provides no isolation here, and when the
  directory is missing it converts a configuration error into
  `226/NAMESPACE`. Alternative considered: keep `ReadWritePaths=` and add
  `-`/`?` prefix or `ReadWritePaths` drop-in; systemd still aborts namespace
  setup on a non-existent path, and removing the redundant line is simpler.
- **Update guidance to `sudo fn join <invite-url>`** in installer output and
  docs, and document the fixed default in `docs/units/fn/calls/cli.md` and
  `docs/units/fn/setup.md`.
- **Patch version bump** (`VERSION` 3.0.0 → 3.0.1) because this is a bug fix.

## Risks / Trade-offs

- [Existing non-root developer workflows relying on implicit `./data/fn`] →
  Document that `--dir`/`FN_DIR` must be passed for custom directories; tests
  and Docker harnesses already pass `--dir` explicitly.
- [A future change moves the installer's agent data directory] → Keep the
  constant and docs clearly tied to the rendered system unit; a test asserts the
  CLI default and installer template agree on `/var/lib/friendsnet/agent`.
- [Systemd version differences on missing paths] → Removing the redundant
  `WritePaths` directive eliminates the namespace failure class regardless of
  systemd version.

## Migration Plan

1. Ship the fixed binary and updated `friendsnet-nebula@.service` template in
   the release bundle.
2. Operators who hit the failure disable the stray membership unit
   (`sudo systemctl disable --now 'friendsnet-nebula@<provider>-<network>.service'`),
   remove the CWD-relative `./data/fn`, and re-run `sudo fn join` on the fixed
   binary (or pass `--dir /var/lib/friendsnet/agent` on an older binary).
3. Rollback is reverting the binary/template; no persisted schema or state
   migration is involved.
