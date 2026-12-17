# Spec Delta

## ADDED Requirements

### Requirement: Device agent default directory

Every `fn` command SHALL default to `$FN_DIR` when set, else
`/var/lib/friendsnet/agent`, matching the installed `friendsnet-agent.service`
and `friendsnet-nebula@.service` units. An explicit `--dir` MUST override both.
`fnd` and `fnl` SHALL keep their user-owned XDG defaults.

#### Scenario: Join uses the installed agent directory

- **WHEN** an operator runs `sudo fn join` without `--dir` or `FN_DIR` from any working directory
- **THEN** the membership, keys, and configuration are written under `/var/lib/friendsnet/agent` and the enabled Nebula unit's configuration path matches that directory

#### Scenario: Other fn commands share the default

- **WHEN** an operator runs `fn status`, `fn sync`, `fn leave`, `fn expose`, or `fn provider ls` without `--dir` or `FN_DIR`
- **THEN** the command opens `/var/lib/friendsnet/agent`

#### Scenario: Explicit directory wins

- **WHEN** the operator passes `--dir DIR` or sets `FN_DIR`
- **THEN** the explicit value is used unchanged by every `fn` command

#### Scenario: Unprivileged misuse fails clearly

- **WHEN** a user without access to `/var/lib/friendsnet/agent` runs an `fn` command without `--dir` or `FN_DIR`
- **THEN** the command fails with a permission error instead of creating a CWD-relative `./data/fn` directory

### Requirement: Nebula unit namespace setup

The installed `friendsnet-nebula@.service` template MUST NOT declare
`ReadWritePaths=` entries for the membership directory that can fail
mount-namespacing setup when the path is absent. It SHALL retain the remaining
hardening: `ProtectSystem=full`, `ProtectHome=true`, `PrivateTmp=true`,
capability bounding and ambient `CAP_NET_ADMIN`/`CAP_NET_BIND_SERVICE`,
`NoNewPrivileges=true`, `RestrictAddressFamilies=`, and `/dev/net/tun` access.

#### Scenario: Missing membership path does not fail namespacing

- **WHEN** a membership instance's configuration directory is absent
- **THEN** systemd sets up the unit namespace and launches Nebula, which reports the missing configuration instead of the unit exiting with `226/NAMESPACE`

#### Scenario: Membership instance keeps TUN access under the sandbox

- **WHEN** a membership instance starts with its configuration present
- **THEN** Nebula runs with the retained filesystem, capability, and `/dev/net/tun` restrictions
