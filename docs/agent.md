# Device agent

`fn` holds device and Nebula keys, joins independent providers, reconciles typed
state into per-membership Nebula instances, renders device-owned exposure, and
reports health. It targets Linux with systemd.

## Layout

With `FN_DIR=/var/lib/friendsnet/agent`:

| Path | Contents |
|---|---|
| `keys/device.key` | Ed25519 device API key, mode `0600` |
| `memberships/<provider>-<network>/nebula.key` | per-membership X25519 key, mode `0600` |
| `memberships/<provider>-<network>/host.crt`, `ca.crt`, `blocklist.txt` | applied state |
| `memberships/<provider>-<network>/config.yml` | rendered Nebula config |
| `config.json` | providers, memberships, guardrails |
| `expose.yaml` | device-owned exposure policy |

The device key is registered with each provider (public key only). Nebula
private keys never leave the device or appear in API requests.

## Join

```bash
fn join 'friendsnet://join#...'                 # interactive, shows trust anchors
fn join "$URL" --yes --expected-cp sha256:... --expected-ca 9f2c...
fn join "$URL" --expected-cp sha256:... --expected-ca 9f2c...
```

Interactive enrollment displays provider, network, CA fingerprint, control-plane
fingerprint, transfer endpoints, proposed name, and groups before confirmation.
Non-interactive enrollment requires expected fingerprints to prevent joining an
unexpected provider.

Enrollment requests contain only public keys and device metadata. The request
also reports existing membership prefixes and local routes so the provider can
issue an IPv6-only certificate when the IPv4 prefix would conflict.

## Status and reconciliation

```bash
fn status
fn status --json
fn sync
fn daemon --interval 60
```

`fn sync` polls each provider through the advertised transfer endpoints in
order, ignores older revisions, validates newer state, detects prefix conflicts
against other memberships and local routes, renders and tests the Nebula config,
swaps files atomically, reloads or restarts the instance, verifies the instance
is healthy, and only then records the revision and reports health. A failed
reload or health check restores the last known good files. Renewal is requested
at 50 percent of certificate lifetime. When every endpoint is unreachable the
last-known-good instance keeps running, retries back off, and no local state is
deleted.

Health reports include the observed instance state and the last live peer
observation. The agent queries `status_command` for the service state and reads
the per-membership Nebula control socket for the hostmap; `handshake_command`,
when set, may instead print an RFC3339 timestamp.

`fn status` lists every provider trust anchor with its advertised transfer
endpoints, then each membership's provider, network, host name, TUN device,
unit, addresses, groups, certificate expiry, revision, instance state, the
transfer endpoint in use, and effective exposure. State polling records which
endpoint succeeded and a newer endpoint list replaces the local list.

## Leave

```bash
fn leave alice/family
```

Only that membership's instance and state are removed; other memberships keep
running.

## Guardrails

The agent rejects any state containing local fields (paths, TUN, listen port,
DNS, unsafe routes, hooks, or firewall rules) because the typed state has no
such fields and decoding rejects unknown fields. Local guardrails include an
allowed/denied port list, an IP-forwarding warning (enabled by default), fixed
paths, `nebula -test` before apply, a post-reload health check, configurable
expiry warning days, and local service/status commands.

```json
{
  "guardrails": {
    "denied_ports": [25],
    "expiry_warn_days": 14,
    "status_command": "systemctl is-active %s",
    "reload_command": "systemctl reload-or-restart %s",
    "restart_command": "systemctl restart %s"
  }
}
```

`handshake_command` is optional; when absent the agent reads the membership's
Nebula control socket for hostmap activity.

## Instance supervision

Each membership has a unique `fnN` TUN device, config directory, and systemd
unit `friendsnet-nebula@<provider>-<network>.service`. Client instances use
`listen.port: 0`; lighthouses use a fixed port. The agent writes files and
signals systemd; it does not own the Nebula process, so tunnels stay up if the
agent is restarted.

See `deploy/systemd/friendsnet-nebula@.service` and
`deploy/systemd/friendsnet-agent.service`.
