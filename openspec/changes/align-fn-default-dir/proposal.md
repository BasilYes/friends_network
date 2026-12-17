# Proposal

## Why

On an installed device the system units run against `/var/lib/friendsnet/agent`,
but the `fn` CLI defaults to the CWD-relative `./data/fn`. Running `sudo fn join`
from any directory other than the agent's data directory therefore writes the
membership under `./data/fn`, then enables and starts
`friendsnet-nebula@<provider>-<network>.service`, whose `ExecStart=` and
`ReadWritePaths=` point at the still-missing
`/var/lib/friendsnet/agent/memberships/<key>`. Systemd fails mount-namespacing
setup with `226/NAMESPACE` in a restart loop, the installed daemon never sees
the membership, and the join is rolled back.

The `fnd` and `fnl` CLIs already resolve their default directories with the
same precedence the installer uses, so they do not have this mismatch.

## What Changes

- `fn` defaults its directory to `$FN_DIR`, else `/var/lib/friendsnet/agent`
  for every subcommand, matching the installed `friendsnet-agent.service` and
  `friendsnet-nebula@.service` units; explicit `--dir` still wins.
- Update the `fn` usage text, installer join guidance, and user/unit docs to
  show the consistent default and `sudo fn join`.
- Drop `ReadWritePaths=@DATA_DIR@/memberships/%i` from the
  `friendsnet-nebula@.service` template. Under `ProtectSystem=full` only
  `/usr`, `/boot`, `/efi`, and `/etc` are read-only, so the membership directory
  is already writable; the line only turned a wrong data-directory path into a
  misleading `226/NAMESPACE` mount-namespacing failure. Keep the rest of the
  unit hardening (`ProtectSystem=full`, `ProtectHome=true`, `PrivateTmp=true`,
  capability bounding, `DeviceAllow=/dev/net/tun rw`, address-family
  restriction).
- Update `fn` CLI and installer tests, and bump `VERSION` (patch: bug fix).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `local-deployment`: The device agent directory default is consistent across
  the installed system units and every `fn` command (`$FN_DIR` else
  `/var/lib/friendsnet/agent`, `--dir` overrides), and the installed Nebula
  template omits the redundant path-restricted `ReadWritePaths=` so a wrong
  membership path fails clearly instead of as a mount-namespacing error.

## Impact

- `cmd/fn/main.go` (default directory, usage text) and `cmd/fn/main_test.go`
- `deploy/systemd/friendsnet-nebula@.service.in`
- `deploy/install.sh` (join guidance) and `scripts/test-installer.sh`
- `docs/units/fn/calls/cli.md`, `docs/units/fn/setup.md`, and any affected
  user docs
- `VERSION`
