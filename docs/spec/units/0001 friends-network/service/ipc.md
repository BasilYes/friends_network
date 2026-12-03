# friends-network — IPC (CLI ↔ local service)

The CLI is not the service. `fnet` is a thin client that a person runs; `fnet service run` is a long-lived process that owns state, the CA, and the Nebula child. Every command a person types becomes a request on a local socket. This file is the contract between those two processes on one machine.

Related: [cli.md](cli.md) · [service.md](service.md) · [api.md](api.md) · [integrations.md](integrations.md)

## Why a separate process

- **The CA key must outlive a command.** Signing is an interactive, audited act; a process that exits cannot hold the unlock state or the audit trail.
- **Nebula is a supervised child.** Something has to keep it running, restart it, and reload it — that is the service, not a one-shot CLI.
- **One writer.** Two CLI invocations racing on `state.sqlite` is how a trust root gets corrupted. The service serialises writes; the CLI never opens the database.

The CLI must therefore never touch the data dir directly. If it did, the separation would be decoration.

## Transport

| Platform | Endpoint | Notes |
|---|---|---|
| Linux | `$XDG_RUNTIME_DIR/fnet/control.sock`, falling back to `/run/user/<uid>/fnet/control.sock` | Unix domain socket, `SOCK_STREAM`. Runtime dir, not the data dir — a socket in `$HOME` survives reboots as a stale file. |
| Windows | `\\.\pipe\fnet-control-<sid>` | Named pipe, message mode. SID in the name prevents cross-session collisions on shared machines. |

Permissions are the authentication:

- Linux: the containing directory is `0700`, the socket `0600`, owned by the invoking user. The service additionally checks `SO_PEERCRED` and refuses any peer whose uid differs — belt and braces, because a mis-set directory mode must not become a privilege boundary failure.
- Windows: pipe ACL grants the owning user only; the service verifies the client's token SID.

No token, no password, no loopback TCP port. A local socket that only the owner can open is the whole auth model, and it is stated so nobody adds a "just in case" secret.

## Framing

Newline-delimited JSON, one object per line, UTF-8, no embedded newlines.

- Maximum line length **1 MiB**; a longer line is refused with `request_too_large` and the connection closed.
- The client writes one request line and reads zero or more event lines followed by exactly one response line.
- The server never writes a partial line: each line is written with a single write and terminated with `\n`.
- Connections are short-lived: one request, its events, one response, close. No pipelining, no multiplexing — a second command opens a second connection.

## Request

```json
{
  "protocol": "1.0",
  "id": "01J8Z4Q9K2",
  "method": "invite.create",
  "params": { "to": "ana", "groups": ["friend"] }
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `protocol` | string | yes | `1.<n>`. Mismatch returns `protocol_mismatch` with the supported range; the CLI prints "service is a different version" rather than a parse error. |
| `id` | string, 1-64 chars | yes | Client-generated correlation id, echoed in every event and in the response. Also appears in the service log. |
| `method` | string | yes | One of the methods below. Unknown method returns `unknown_method`. |
| `params` | object | no | Method-specific; absent is treated as `{}`. Unknown keys are rejected, not ignored. |

## Response

Success:

```json
{ "id": "01J8Z4Q9K2", "ok": true, "result": { "blob": "fnet1_…", "expiresAt": "2026-12-03T05:39:00Z" } }
```

Failure:

```json
{ "id": "01J8Z4Q9K2", "ok": false, "error": { "code": "invite_expired", "message": "This invite has expired. Ask the owner for a new one." } }
```

| Field | Type | Required | Description |
|---|---|---|---|
| `id` | string | yes | Echo of the request id. A mismatched id is a protocol violation; the client discards the line and fails. |
| `ok` | boolean | yes | `true` exactly when `result` is present. |
| `result` | object | when `ok` | Method-specific. |
| `error.code` | string | when not `ok` | Stable code, see below. |
| `error.message` | string | when not `ok` | One sentence a person can act on. Never contains key material, tokens, or paths outside the data dir. |
| `error.retryAfterSeconds` | integer | no | Present on `service_busy` and `owner_offline`. |

## Events

Long-running methods emit progress before the final response, so the CLI can show what is happening instead of hanging:

```json
{ "id": "01J8Z4Q9K2", "event": "progress", "state": "waiting for owner", "detail": "contacting lighthouse" }
```

| Field | Type | Required | Description |
|---|---|---|---|
| `event` | `progress` | yes | Only event type in protocol 1. |
| `state` | string | yes | Machine-readable state: `starting`, `signing`, `contacting lighthouse`, `waiting for owner`, `reloading`. |
| `detail` | string | no | Human-readable extra, printed after the state. |

The CLI prints events to **stderr**, so `--output json` on stdout stays a single clean object.

## Methods

Names are `domain.verb`. Parameters mirror the CLI arguments, with flags resolved before the call — the service never parses argv.

| Method | Params | Result | Used by |
|---|---|---|---|
| `status.get` | `{ "peers": bool }` | identity, tunnel state, exposed ports, invites, warnings | `fnet status` |
| `version.get` | `{}` | service version, protocol, detected `nebula`/`nebula-cert` versions | `fnet version` |
| `config.path` | `{}` | data dir, CA cert, CA key, host dir, config, database, audit log | `fnet config path` |
| `network.init` | `{ "network", "cidr"?, "encrypt": bool, "caDir"? }` | network name, range, host, fingerprint, rotation dates | `fnet init` |
| `ca.fingerprint` | `{ "verify"? }` | fingerprint, or a mismatch error | `fnet ca fingerprint` |
| `lighthouse.init` | `{ "listen"?, "publicIp"?, "tokenTtl"? }` | public IP, port, TLS pin, bootstrap token | `fnet lighthouse init` |
| `lighthouse.join` | `{ "endpoint", "token" }` | installed certificate digest, overlay IP | `fnet lighthouse join` |
| `invite.create` | `{ "to", "groups", "name"?, "ip"? }` | blob, expiry | `fnet invite` |
| `invite.list` | `{ "state"? }` | rows without tokens | `fnet invites list` |
| `invite.revoke` | `{ "id" }` | `{ "revoked": bool }` | `fnet invites revoke` |
| `join.run` | `{ "blob", "name"?, "start": bool }` | host name, overlay IP, groups, config path | `fnet join` |
| `policy.allow` | `{ "group", "proto", "port"?, "note"? }` | rule set size, reload result | `fnet policy allow` |
| `policy.deny` | `{ "group", "proto", "port"? }` | rule set size, reload result | `fnet policy deny` |
| `policy.list` | `{ "group"?, "drift": bool }` | rules, drift flag | `fnet policy list` |
| `service.shutdown` | `{}` | `{ "stopping": true }` | `fnet service stop` |

`join.run` and `lighthouse.join` are the only methods that make outbound network calls; everything else is local. Neither ever returns key material.

## Error codes

| Code | Meaning | CLI behaviour |
|---|---|---|
| `daemon_unavailable` | Socket missing or connection refused | exit 6, "service is not running" |
| `unauthorized_peer` | Caller's uid or SID differs | exit 5, logged with the peer identity |
| `protocol_mismatch` | Client and service disagree on version | exit 4, names both versions |
| `unknown_method` | Method not in this protocol | exit 2 |
| `invalid_request` | Params fail validation | exit 2, names the field |
| `request_too_large` | Line exceeded 1 MiB | exit 2 |
| `service_busy` | Another mutating request holds the lock | exit 6, with `retryAfterSeconds` |
| `owner_offline` | Relay target unreachable | exit 6 |
| `invite_expired` / `invite_used` | Dead invite | exit 7 |
| `ip_conflict` | Address already taken | exit 4 |
| `identity_exists` | Refusing to regenerate an identity | exit 4 |
| `internal` | Unexpected failure | exit 1, with the `id` for the log |

This set is closed. The CLI maps codes to exit codes mechanically; it does not interpret messages, and it must never branch on `message` text.

## Timeouts and cancellation

| Side | Behaviour |
|---|---|
| CLI | 30 s default per request; 180 s for `network.init`, `lighthouse.join`, `join.run`. On expiry: print `service did not respond`, exit 6, close the socket. |
| Service | 300 s hard cap per request. Exceeding it cancels the operation and answers `internal` rather than dying. |
| Cancellation | Closing the connection cancels the request at the next await point. A signing operation that has already called `nebula-cert` runs to completion — half-signed state is worse than a wasted certificate. |

## Concurrency

- Read methods (`status.get`, `config.path`, `invite.list`, `policy.list`, `version.get`) run concurrently.
- Mutating methods take one exclusive lock; a second one gets `service_busy` with `retryAfterSeconds: 2` instead of blocking, so a stuck CLI never wedges the service.
- The service is the only process that opens `state.sqlite`.

## Versioning

`protocol` in every request, `1.<n>`. A breaking change bumps the major and the service refuses older clients with `protocol_mismatch` naming both versions. The CLI never downgrades silently, because a mismatched client writing through an older method set is exactly how a spec drifts from reality.

## Deliberately absent

- No TCP listener. A loopback port is reachable by every local user and by anything that can bind it first.
- No remote IPC. The policy editor is local-only; the service exposes nothing to another machine except the HTTPS listener in [api.md](api.md).
- No streaming of certificate bytes to the CLI. The CLI prints paths and digests, never keys.
