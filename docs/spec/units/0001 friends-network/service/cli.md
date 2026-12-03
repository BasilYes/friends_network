# friends-network — CLI reference

The complete command surface of `fnet`. `fnet` is a client: every command becomes a request to the local `fnet service run` over a Unix socket (Linux) or named pipe (Windows). Format, framing, methods and error codes are in [ipc.md](ipc.md). The CLI never reads or writes the data dir itself.

Related: [service unit](service.md) · [ipc.md](ipc.md) · [database](../database/database.md) · [integrations](integrations.md) · processes [network-bootstrap](../../../processes/network-bootstrap/network-bootstrap.md), [enrollment](../../../processes/enrollment/enrollment.md), [policy-change](../../../processes/policy-change/policy-change.md)

## Contents

| Group | Commands |
|---|---|
| Setup | `fnet service run`, `fnet service stop`, `fnet init`, `fnet ca fingerprint`, `fnet lighthouse init`, `fnet lighthouse join` |
| Invites | `fnet invite`, `fnet invites list`, `fnet invites revoke` |
| Joining | `fnet join` |
| Policy | `fnet policy allow`, `fnet policy deny`, `fnet policy list` |
| Inspection | `fnet status`, `fnet config path`, `fnet version` |

## Global options

Accepted by every command, before or after the subcommand.

| Option | Type | Default | Description |
|---|---|---|---|
| `--data-dir <path>` | path | OS config dir, e.g. `~/.config/fnet` | State root: keys, certificates, generated configs, `state.sqlite`. The CA key lives here and nowhere else. |
| `--network <name>` | string | the only network in the data dir, if exactly one | Selects a network when several exist in one data dir. Ambiguity is an error, never a guess. |
| `--output <fmt>` | `text` \| `json` | `text` | `json` prints one machine-readable object per command; used by tests and by the code agent's fixtures. |
| `--yes` | flag | off | Skips confirmations. Never skips refusals — `--yes` cannot overwrite an existing CA. |
| `--verbose` | flag | off | Adds the underlying `nebula-cert` and `nebula ctl` invocations. Never prints key material or tokens. |

## Exit codes

| Code | Meaning | Typical cause |
|---|---|---|
| 0 | Success | — |
| 1 | Unexpected internal error | Unhandled failure; report with `--verbose` output |
| 2 | Usage error | Unknown flag, missing argument, invalid value |
| 3 | Not configured | Command needs a CA or a certificate that does not exist yet |
| 4 | State conflict | CA already exists, host already enrolled, address in use |
| 5 | Verification failed | Wrong passphrase, fingerprint mismatch, signature did not verify |
| 6 | Unreachable | Lighthouse offline, owner host off the overlay, network error |
| 7 | Invite dead | Expired or already used |

Commands that map to API errors use the same numbering as the codes table in [api.md](api.md#codes), so a script can branch on the exit code without parsing text.

## fnet service run

Start the local service in the foreground. This is the process every other command talks to; the systemd unit (Linux) or service wrapper (Windows) runs exactly this command.

```
fnet service run [--listen <addr:port>] [--log-level <level>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--listen <addr:port>` | socket address | no | Public listener bind address, default `0.0.0.0:4243`. Only meaningful on a lighthouse. |
| `--log-level <level>` | `error`\|`warn`\|`info`\|`debug` | no | Default `info`. |

Opens the local control socket (see [ipc.md](ipc.md)) and, if this host has a certificate, starts and supervises Nebula. If a `ca.key` is present on a host that should not sign, it refuses to start and names the file.

## fnet service stop

Ask the running service to shut down cleanly: stop the Nebula child, close the socket, exit 0.

```
fnet service stop
```

Exits 6 with `service is not running` when nothing is listening. There is no `--force`; a service that will not stop is a bug to investigate, not to signal-kill from a second terminal.

## fnet init

Create a network on this machine: CA keypair, this host's own certificate, an overlay range, and a recording of the rotation dates. Idempotent in the safe direction — it refuses to touch an existing CA.

```
fnet init --network <name> [--cidr <range>] [--no-encrypt] [--ca-dir <path>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--network <name>` | string, 1-64 chars, `[a-z0-9-]` | yes | Network name. Also the CA subject name and the default generated config basename. |
| `--cidr <range>` | CIDR inside `10.0.0.0/8`, prefix `/24` or narrower | no | Overlay range. Omitted: draws a random `10.x.y.0/24` that overlaps no network this machine already joined. |
| `--no-encrypt` | flag | no | Writes `ca.key` unencrypted at mode 0600, prints the resulting exposure, and records a `ca-unencrypted` audit row. |
| `--ca-dir <path>` | path | no | Where `ca.crt` / `ca.key` live. Defaults to `<data-dir>/ca/`. Use a mount point for removable media. |

Prompts for a passphrase twice when encryption is on (default). Passphrase is never accepted as an argument — arguments are visible in the process list.

**Output:** network name, overlay range, this host's name and overlay IP, CA fingerprint, CA and host rotation dates.

**Refuses when:** a CA already exists at the target path (exit 4) · the range overlaps a network this machine already joined (exit 4) · the range is wider than `/24` or outside `10.0.0.0/8` (exit 2) · the two passphrase entries differ (exit 5).

```bash
fnet init --network acme
fnet init --network acme --cidr 10.42.7.0/24 --no-encrypt
```

## fnet ca fingerprint

Print the CA fingerprint without touching the CA private key. This is the value quoted in every invite.

```
fnet ca fingerprint [--ca-dir <path>] [--verify <fingerprint>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--verify <fingerprint>` | 64 hex chars | no | Compares against the stored value and exits 5 on mismatch, instead of printing. |

Reads `ca.crt` only; requires no passphrase. Safe to run on a machine where the key is on removable media that is not mounted — in that case it reports that `ca.crt` was found but the key was not, which is the expected offline posture.

## fnet lighthouse init

Prepare this machine to be a lighthouse: generate its keypair if absent, and print everything the owner needs to carry to the signing host.

```
fnet lighthouse init [--listen <addr:port>] [--public-ip <ipv4>] [--token-ttl <duration>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--listen <addr:port>` | socket address | no | Bind address. Default `0.0.0.0:4243`. |
| `--public-ip <ipv4>` | IPv4 | no | Advertised address. Detected when the host has exactly one global address; otherwise required. |
| `--token-ttl <duration>` | duration | no | Lifetime of the printed bootstrap token. Default `15m`, matching the invite window; the token only needs to survive the walk from the VPS console to the owner's machine. |

**Output:** public IP, port, TLS SPKI fingerprint, and the bootstrap token. The key is generated here and never leaves this machine; if a keypair already exists, it is reused and the command says so instead of regenerating (exit 0).

**Refuses when:** a certificate is already installed — re-running would invalidate every peer that trusts the current identity (exit 4).

## fnet lighthouse join

Run on the owner's machine. Proves the lighthouse is the one named in the token, signs its certificate, and delivers it sealed.

```
fnet lighthouse join --endpoint <ip:port> --token <bootstrap-token>
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--endpoint <ip:port>` | socket address | yes | The lighthouse's public address, as printed by `lighthouse init`. |
| `--token <bootstrap-token>` | string | yes | The token printed on the lighthouse console. Carries its public key and expiry. |

**Sequence:** fetch identity → compare public key with the token → request a signature over the nonce → verify it → sign the certificate with `nebula-cert sign -in-pub` → seal and deliver → render configs.

**Refuses when:** the returned key differs from the token (exit 5) · the nonce signature does not verify (exit 5) · the token expired (exit 7) · the CA needed for signing is locked and the passphrase is wrong (exit 5) · the lighthouse reports an existing identity (exit 4).

**Never:** writes `ca.key` outside the data dir, sends a private key anywhere, or signs a key it generated itself.

## fnet invite

Issue a single-use invitation to one device.

```
fnet invite --to <label> --group <group> [--group <group>...] [--name <hostname>] [--ip <overlay-ip>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--to <label>` | string, free text | yes | Who it is for; recorded in the audit row and shown by `invites list`. Not a secret. |
| `--group <group>` | string, repeatable | yes | Security group(s) signed into the certificate. Must be a group the CA is allowed to issue; a typo is rejected, not discovered later. |
| `--name <hostname>` | `[a-z0-9][a-z0-9-]{1,62}` | no | Fixes the device name. Omitted: the device proposes one. |
| `--ip <overlay-ip>` | IPv4 inside the network range | no | Reserves a specific address. Omitted: first free address, reserved at invite time. |

Lifetime is fixed at **15 minutes** and single use; there is no flag to change it, deliberately.

**Output:** one copyable blob (versioned, base64url) plus the expiry on the same line. Nothing else is needed by the friend — the blob carries lighthouse address, port, TLS pin, CA fingerprint and the token.

## fnet invites list

List invitations with state, so an owner can see what is outstanding before issuing another.

```
fnet invites list [--state <state>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--state <state>` | `live`\|`used`\|`expired`\|`revoked`\|`all` | no | Default `live`. |

Columns: id, label, groups, overlay IP, created, expires, state. Token values are never printed — only their hashes are stored.

## fnet invites revoke

Kill an unused invite. This is not certificate revocation: an already-issued certificate stays valid until it expires.

```
fnet invites revoke <invite-id>
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `<invite-id>` | integer | yes | Id from `invites list`. |

Revoking a used or already-revoked invite exits 0 and changes nothing.

## fnet join

Run on the new device. The only command a friend needs.

```
fnet join <blob> [--name <hostname>] [--start]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `<blob>` | string | yes | The invite blob, pasted verbatim. Whitespace and line breaks are tolerated. |
| `--name <hostname>` | `[a-z0-9][a-z0-9-]{1,62}` | no | Proposed device name. Ignored when the invite fixed one. |
| `--start` | flag | no | Start Nebula after writing the config. Without it, the config is written and the tunnel is left down. |

**Sequence:** parse the blob locally (fail before any network call) → `nebula-cert keygen` on this device → `POST /v1/enroll` with pinned TLS → verify the chain against the invite's CA fingerprint → write config → optionally start Nebula.

**Refuses when:** the blob is malformed, truncated, or a newer version (exit 2) · the invite expired or was used (exit 7) · the owner is offline (exit 6) · the CA fingerprint does not match (exit 5), in which case no config is written.

## fnet policy allow

Open one inbound port on this host.

```
fnet policy allow --group <group> (--tcp <port> | --udp <port> | --icmp) [--note <text>]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--group <group>` | string | yes | Source security group, as signed into peer certificates. A group no certificate carries is rejected (exit 2). |
| `--tcp <port>` | integer 1-65535 | one of | TCP port to admit. |
| `--udp <port>` | integer 1-65535 | one of | UDP port to admit. |
| `--icmp` | flag | one of | ICMP. No port; matches the seeded default rule. |
| `--note <text>` | string | no | Why it was opened. Appears in `policy list` next to the age. |

**Applies as:** validate → insert row → render to `config.yaml.new` → `nebula -test` → atomic rename → `nebula ctl reload`. A failure at any step leaves the previous config serving.

Adding a rule that already exists exits 0 and reports "already allowed" rather than duplicating it.

## fnet policy deny

Close one inbound port on this host.

```
fnet policy deny --group <group> (--tcp <port> | --udp <port> | --icmp)
```

Same arguments as `allow`. Removing a rule that does not exist exits 0 and changes nothing. Removing the last ICMP rule is allowed, with a warning that reachability can no longer be verified by ping. Established connections may survive the reload through conntrack; the command says so.

## fnet policy list

Show what this host actually enforces.

```
fnet policy list [--group <group>] [--drift]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--group <group>` | string | no | Filter by source group. |
| `--drift` | flag | no | Only report rules where the stored row and the running config disagree. Exit 4 when drift exists, so a monitoring check can use it. |

Columns: group, protocol, port, action, opened, age, note. A footer states whether the running config matches the rows.

## fnet status

One screen: identity, tunnel, peers, exposed ports, outstanding invites, warnings.

```
fnet status [--peers] [--json]
```

| Argument | Type | Required | Description |
|---|---|---|---|
| `--peers` | flag | no | Also list known peers with their handshake age. |
| `--json` | flag | no | Shortcut for `--output json`. |

Always prints, even when healthy: the exposed TCP/UDP port list (possibly empty), and any `ca-unencrypted` warning. "Tunnel up, nothing but ping" must look like the intended state, not a failure.

## fnet config path

Print the paths this installation uses — for scripts, backups and the code agent's tests.

```
fnet config path [--json]
```

Outputs: data dir, CA cert, CA key, host dir, generated Nebula config, database, audit log.

## fnet version

Print version, protocol version, and the detected `nebula` / `nebula-cert` versions. Exits 4 when a required binary is missing or a version is outside the supported range, so an installer can gate on it.

```
fnet version [--json]
```

## Scripting notes

- `--output json` on every command; one object per invocation, no prose on stdout.
- Exit codes are stable and documented above; text output is not a contract.
- Every command requires the local service to be running. Without it: exit 6, `service is not running`, with the command to start it.
- Nothing prints a token, private key or passphrase, at any verbosity.
- `fnet` never writes outside the data dir, except generated Nebula configs at the path `config path` reports — and the CLI does not write those either; the service does.
