# Device agent

`fn` holds device and Nebula keys, joins independent providers, reconciles typed
state from a lighthouse cache into per-membership Nebula instances, renders
device-owned exposure, and keeps health local. It targets Linux with systemd.

## Layout

With `FN_DIR=/var/lib/friendsnet/agent`:

| Path | Contents |
|---|---|
| `keys/device.key` | Ed25519 host-authentication key, mode `0600` |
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

Enrollment uses only the single lighthouse named in the invite; it does not
fail over to another endpoint. The agent signs an `enroll` preamble, encrypts
the invitation acceptance to the invite's one-time X25519 key, and sends it
through the lighthouse. It reports existing membership prefixes and local routes
so the provider can issue an IPv6-only certificate when the IPv4 prefix would
conflict. The provider is never contacted directly.

## Status and reconciliation

```bash
fn status
fn status --json
fn sync
fn daemon --interval 60
```

`fn sync` asks each advertised lighthouse in order for the membership's cached
entry, ignores older revisions, verifies the provider signature and every
binding, decrypts the state with the membership's Nebula key, detects prefix
conflicts against other memberships and local routes, renders and tests the
Nebula config, swaps files atomically, reloads or restarts the instance, and
verifies the instance is healthy before recording the revision. A failed reload
or health check restores the last known good files. The agent never requests
renewal and never contacts the provider; renewals arrive as newer cached
revisions published by the provider. When every endpoint is unreachable the
last-known-good instance keeps running, retries back off, and no local state is
deleted.

Detailed health stays local. `fn status` queries `status_command` for the
service state and reads the per-membership Nebula control socket for the
hostmap; `handshake_command`, when set, may instead print an RFC3339 timestamp.
The lighthouse reports only observed last-fetch time and applied revision to the
provider.

`fn status` lists every provider trust anchor with its control-plane signing
key and advertised transfer endpoints, then each membership's provider,
network, host name, TUN device, unit, addresses, groups, certificate expiry,
revision, instance state, the transfer endpoint in use, and effective exposure.
State polling records which endpoint succeeded and a newer endpoint list
replaces the local list.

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
