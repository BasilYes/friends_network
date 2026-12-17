# Agent setup and operation

The device agent is a root-owned system service because it creates TUN devices
and signals Nebula units. It targets Linux with systemd.

## Install

The release bundle is self-contained. Extract it and select `fn`:

```bash
tar xzf friendsnet-linux-amd64.tar.gz
cd friendsnet-linux-amd64
./install.sh fn
```

An ordinary user does not need to start the whole command with `sudo`: the
installer installs any selected `fnd`/`fnl` components as that user, then
re-invokes only the `fn` phase through `sudo`. Running the installer as root
accepts only `fn` and rejects `fnd`/`fnl`. On a terminal with no arguments it
shows a component picker; positional names or `--components` work
non-interactively.

The root `fn` phase detects `nebula` through `NEBULA_BIN`, `--nebula-bin`, or
`command -v nebula`, falling back to `/usr/bin/nebula`. It warns when the
executable is missing but still completes the install using that fallback path.

Every `fn` command defaults to `$FN_DIR` when set, else
`/var/lib/friendsnet/agent`, matching the installed agent and Nebula units;
`--dir DIR` overrides both. Use the same `--dir` or `FN_DIR` value consistently
for custom deployments. `fnd` and `fnl` keep their user-owned XDG defaults.

It installs `fn` into `/usr/local/bin` (unless `PREFIX` is set), renders
`friendsnet-agent.service` and `friendsnet-nebula@.service` into
`/etc/systemd/system` with the detected Nebula path (unless `UNITDIR` is set),
reloads systemd, and runs `systemctl enable --now friendsnet-agent.service`. The
agent unit is enabled and started immediately, so periodic reconciliation begins
without a manual `systemctl` step. The `friendsnet-nebula@.service` template is
installed but not enabled globally; each membership instance is enabled when it
is applied.

## Join a device

```bash
sudo fn join 'friendsnet://join#...'
```

`fn join` writes to `/var/lib/friendsnet/agent` by default (or `$FN_DIR`, or
`--dir DIR`), matching the installed system units, so it can be run from any
working directory. Interactive join displays the provider, network, control-plane pin, CA
fingerprint, transfer endpoints, proposed name, and proposed groups before asking
for confirmation. Non-interactive join requires both expected pins:

```bash
sudo fn join "$URL" --yes \
  --expected-cp sha256:... \
  --expected-ca 9f2c...
```

A missing or mismatched pin stops before any network exchange. Obtain the
control-plane fingerprint from `fnd identity show` or the provider's init output,
and the CA fingerprint from `fnd ca ls --network family`.

Enrollment uses only the single lighthouse named in the invite; it does not fail
over. The agent signs an `enroll` preamble, encrypts its acceptance to the
invite's one-time X25519 key, and sends it through the lighthouse. It reports its
existing membership prefixes and local routes so the provider can issue an
IPv6-only certificate when the IPv4 prefix would conflict. The provider is never
contacted directly.

Applying the membership automatically enables and starts its
`friendsnet-nebula@<provider>-<network>` unit through the configured
`enable_command`, before reloading or restarting the instance. If the enable
command fails, the apply is rolled back and the previous configuration is kept,
so no separate `systemctl enable --now` step is needed after joining.

## Run at boot

The installer already enabled and started `friendsnet-agent.service`, so no
manual `systemctl start` or `systemctl enable` is required. Joining a device
enables and starts its `friendsnet-nebula@<provider>-<network>` instance
automatically, and leaving disables and stops it.

If you installed the units by hand, run `sudo systemctl daemon-reload` and
`sudo systemctl enable --now friendsnet-agent` first.
`friendsnet-agent` runs `fn daemon --dir /var/lib/friendsnet/agent --interval 60`
and reconciles on a loop. Each membership's Nebula unit is supervised by systemd
and is enabled and started by the agent when applied. If a provider is offline,
existing tunnels keep working with the current certificate and the agent retries
with backoff.

The agent unit drops capabilities to `CAP_NET_ADMIN`, `CAP_NET_BIND_SERVICE`, and
`CAP_NET_RAW`, uses `ProtectSystem=full`, `ProtectHome=true`, and a
`StateDirectory`. The Nebula template retains `ProtectSystem=full`,
`ProtectHome=true`, `PrivateTmp=true`, `NoNewPrivileges=true`, capability
bounding (`CAP_NET_ADMIN`, `CAP_NET_BIND_SERVICE`, `CAP_NET_RAW`) with ambient
`CAP_NET_ADMIN` and `CAP_NET_BIND_SERVICE`,
`RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK`, and
`DeviceAllow=/dev/net/tun rw`. It declares no path-restricted `ReadWritePaths=`
entries, so a missing membership directory is reported by Nebula instead of
failing systemd mount-namespacing setup.

## Guardrails

Local safety limits live in `config.json`:

- `allowed_ports` restricts what may be exposed; `denied_ports` always wins.
- `expiry_warn_days` controls the certificate warning window (default 14).
- `enable_command` (`systemctl enable --now %s`) and `disable_command`
  (`systemctl disable --now %s`) control membership service lifecycle on apply
  and leave; `status_command` (`systemctl is-active %s`), `reload_command`
  (`systemctl reload-or-restart %s`), `restart_command` (`systemctl restart %s`)
  control local service operations.
- `warn_ip_forwarding` defaults to on; `fn status` warns when forwarding is
  enabled so multi-membership devices do not silently route between networks.
- `config_test_path` defaults to `nebula`; a `nebula -test` runs before apply when
  the binary is present.
- `handshake_command`, when set, may print an RFC3339 timestamp; otherwise the
  agent reads the membership's Nebula control socket.

State decoding is strict and rejects any device-local field a provider might try
to inject (paths, TUN, ports, DNS, unsafe routes, hooks, firewall).

## Status

```bash
fn status
fn status --json
fn sync
```

`fn status` shows provider anchors, memberships, addresses, groups, certificate
expiry, revision, instance state, the endpoint in use, and effective exposure.
`fn sync` performs one reconciliation pass for every membership.

## Leave

```bash
fn leave alice/family
```

The agent disables and stops that membership's unit through `disable_command`,
then removes its directory and state; other memberships keep running. If the
disable or stop command fails, the membership is left intact so the leave can be
retried.

## Upgrade

Re-run the bundle installer with `fn` selected. It enables and starts the agent
unit; if an agent is already running the old binary, restart it to load the new
one:

```bash
./install.sh fn
sudo systemctl restart friendsnet-agent
```

Member units and state stay in place. Membership configurations are re-rendered
from the last known state on the next pass.
