# Agent setup and operation

The device agent is a root-owned system service because it creates TUN devices
and signals Nebula units. It targets Linux with systemd.

## Install

```bash
sudo install -m 0755 fn /usr/local/bin/fn
```

`deploy/install.sh` installs `fn` along with the two system units by default:

```bash
sudo deploy/install.sh
```

or with a release tree:

```bash
sudo SRC=dist/friendsnet-<version>-linux-amd64 deploy/install.sh
```

It places `friendsnet-agent.service` and `friendsnet-nebula@.service` in
`/etc/systemd/system`, then reloads systemd. The provider and lighthouse are not
installed by this path; they are unprivileged user services created by their own
`init` commands.

## Join a device

```bash
sudo fn join 'friendsnet://join#...'
```

Interactive join displays the provider, network, control-plane pin, CA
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

## Run at boot

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now friendsnet-agent
sudo systemctl enable --now friendsnet-nebula@<provider>-<network>
```

`friendsnet-agent` runs `fn daemon --dir /var/lib/friendsnet/agent --interval 60`
and reconciles on a loop. Each membership's Nebula unit is supervised by systemd
and is enabled separately. If a provider is offline, existing tunnels keep
working with the current certificate and the agent retries with backoff.

The agent unit drops capabilities to `CAP_NET_ADMIN`, `CAP_NET_BIND_SERVICE`, and
`CAP_NET_RAW`, uses `ProtectSystem=full`, `ProtectHome=true`, and a
`StateDirectory`. The Nebula template additionally allows `/dev/net/tun`.

## Guardrails

Local safety limits live in `config.json`:

- `allowed_ports` restricts what may be exposed; `denied_ports` always wins.
- `expiry_warn_days` controls the certificate warning window (default 14).
- `status_command` (`systemctl is-active %s`), `reload_command`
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

Only that membership's unit, directory, and state are removed; other memberships
keep running.

## Upgrade

Stop `friendsnet-agent`, replace `/usr/local/bin/fn`, and start it again. Member
units and state stay in place. Membership configurations are re-rendered from the
last known state on the next pass.
