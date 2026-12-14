# Agent state

The agent owns a directory of files. It has no database and no listener. Every
file is device-local; none is provider-controlled.

## Directory

With the default installed layout, `FN_DIR=/var/lib/friendsnet/agent`:

| Path | Mode | Contents |
| --- | --- | --- |
| `config.json` | `0600` | Providers, memberships, guardrails, and each membership's last known state. |
| `expose.yaml` | `0600` | Device-owned exposure policy. |
| `keys/device.key` | `0600` | PEM PKCS#8 Ed25519 device key used to sign host preambles. |
| `memberships/<provider>-<network>/nebula.key` | `0600` | PEM Nebula X25519 private key for one membership. |
| `memberships/<provider>-<network>/nebula.pub` | `0600` | Matching PEM public key. |
| `memberships/<provider>-<network>/ca.crt` | `0600` | Trust bundle from the provider. |
| `memberships/<provider>-<network>/host.crt` | `0600` | The membership certificate. |
| `memberships/<provider>-<network>/blocklist.txt` | `0600` | Revoked fingerprints for this network. |
| `memberships/<provider>-<network>/config.yml` | `0600` | Rendered Nebula configuration. |
| `memberships/<provider>-<network>/control.sock` | runtime | Nebula local control socket for hostmap health. |

Directories are created mode `0700`. `.stage-*` directories may exist briefly
during apply.

## `config.json`

```json
{
  "providers": [],
  "memberships": [],
  "guardrails": {}
}
```

- **`providers[]`** records a trust anchor: provider ID and name, network ID and
  name, control-plane fingerprint and signing public key, CA fingerprint, and the
  advertised transfer endpoints.
- **`memberships[]`** records one joined network: key (`<provider>-<network>`),
  provider and network IDs and names, host ID and name, TUN device (`fnN`),
  service unit (`friendsnet-nebula@<key>.service`), revision, last certificate
  fingerprint and expiry, last handshake, endpoint in use, instance state,
  groups, overlay IPs, advisory exposure hints, and the last known good state.
- **`guardrails`** holds the local limits and commands listed in
  [setup.md](setup.md#guardrails).

Provider records and memberships are keyed by the provider/network pair. The
first free `fnN` TUN name is assigned at join; memberships never share one.

## Key handling

- The device key is generated on first open and stored only as a private PKCS#8
  PEM with mode `0600`. The public key is sent in preambles and enrollment; the
  private key never leaves the directory.
- Each membership gets its own Nebula keypair. The private key is used to decrypt
  provider-published state and to run that membership's Nebula instance; it is
  never included in a request.
- Configuration saves and file swaps are atomic. A failed apply restores the
  previous `ca.crt`, `host.crt`, `nebula.key`, `blocklist.txt`, and `config.yml`.

## Device-owned fields

The agent, not the provider, chooses: the directory, TUN device name and MTU,
listen port (`0`, with Nebula choosing), local API socket, firewall base policy,
exposure rules, DNS, unsafe routes, hooks, and service commands. Provider state
that names any of these is rejected by strict decoding and by state validation.

## Reconciliation record

On a successful apply the membership stores:

- the applied network revision,
- the new certificate fingerprint and expiry,
- groups and overlay IPs,
- host ID and name,
- a copy of the last known good `State`.

This is what `fn status` reports and what keeps an offline membership running.
Nothing is deleted when every endpoint is unreachable; retries back off and the
instance keeps its last configuration.
