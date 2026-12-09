# API v1 contract

All components speak API version `1`. Every request and response is JSON.
Unknown fields are rejected when a typed document is decoded, which is how the
agent enforces the provider/device authority boundary.

The machine-readable examples live in [`examples/`](examples/) and are parsed by
`docs/docs_test.go`.

## Transfer endpoint format

A transfer endpoint is an ordered `host:port` address of a public lighthouse
listener. It forwards raw TCP bytes to the provider over a provider-initiated
tunnel; it is not an overlay route and never appears in `static_host_map`.

```json
{
  "lighthouse_id": "lh_5d0f...",
  "address": "lh1.example.net:20001",
  "nebula_underlay": "lh1.example.net:4242"
}
```

## Signed device requests

The agent signs every authenticated request with its Ed25519 device key. The
signature is bound to the provider identifier, not to a transfer endpoint, so
changing lighthouses does not invalidate a session.

Headers:

| Header | Meaning |
|---|---|
| `X-Friendsnet-Provider` | Provider ID (the signature audience) |
| `X-Friendsnet-Device-Key` | base64 raw Ed25519 public key |
| `X-Friendsnet-Timestamp` | Unix seconds |
| `X-Friendsnet-Nonce` | random per-request nonce; reusing one is rejected |
| `X-Friendsnet-Signature` | base64 Ed25519 signature |
| `X-Friendsnet-API-Version` | `1` |

Canonical bytes, joined by `\n`:

```text
FNSIG1
<provider_id>
<METHOD>
<request-uri-including-query>
<hex sha256 of body>
<unix timestamp>
<nonce>
```

The provider rejects timestamps outside a five-minute window, signatures that
do not verify, and nonces it has already seen within that window.

## Invite

See [`examples/invite.json`](examples/invite.json). Invite links carry a
base64url JSON payload in the URL fragment:

```text
friendsnet://join#<base64url(invite json)>
```

The fragment is never sent to a web server. The invite contains the transfer
endpoint list, provider ID and display name, network ID and name, the provider
control-plane SPKI fingerprint, the CA fingerprint, a single-use token, and an
optional proposed host name and groups.

## Enrollment

`POST /v1/enroll` through any advertised transfer endpoint. The request carries
public keys only:

```json
{
  "api_version": "1",
  "network_id": "nw_...",
  "token": "single-use-token",
  "device": {"name": "laptop", "os": "linux", "arch": "amd64", "agent_version": "1.0.0"},
  "nebula_public_key": "-----BEGIN NEBULA X25519 PUBLIC KEY-----\n...",
  "device_public_key": "base64-ed25519-public-key",
  "existing_prefixes": ["fd12:3456:789a::/64"],
  "conflicting_routes": ["10.73.14.0/24"]
}
```

The response is `{"state": <State>}`. The provider signs a Nebula certificate
version 2 and marks the invite used. A reused, revoked, or expired token is
rejected with an error code of `used`, `forbidden`, or `expired`. Host
certificate networks carry the assigned address with the containing network
prefix length (for example `10.73.14.5/24`), which Nebula requires for peers to
share a VPN network; the state's display addresses remain host prefixes.

## State

`POST /v1/state` (signed) with `{"network_id": "nw_..."}`. See
[`examples/state.json`](examples/state.json). The state is typed and
network-scoped:

- provider and network identity, control-plane fingerprint
- allowed CIDRs, group catalog, known host names
- membership certificate, CA trust bundle, blocklist, addresses, groups
- lighthouse overlay addresses and public underlay addresses
- transfer endpoint list
- monotonically increasing revision

It contains no local paths, TUN device, listen port, DNS, unsafe routes, hooks,
or firewall rules. Those are device-owned.

## Renewal

`POST /v1/renew` (signed) with `{"api_version":"1","network_id":"nw_..."}`. The
provider re-signs the same public key, name, addresses, and groups. An expired
host certificate does not require a new invite.

## Health

`POST /v1/health` (signed). The agent reports the applied revision, certificate
fingerprint and expiry, instance state, last handshake, agent version, transfer
endpoint in use, and the effective exposure rules for this membership only.

## Errors

```json
{"code": "incompatible_version", "message": "unsupported API version \"0\"; this provider supports 1", "supported_version": "1"}
```

Codes: `bad_request`, `unauthorized`, `forbidden`, `not_found`, `conflict`,
`expired`, `used`, `incompatible_version`, `rate_limited`, `unavailable`,
`internal`.

## Local agent configuration

See [`examples/agent-config.json`](examples/agent-config.json). The file lives
at `$FN_DIR/config.json` and contains provider trust anchors, memberships, and
local guardrails. Device and Nebula private keys live beside it with mode
`0600`; they are never part of an API request.

## Exposure policy

The local `expose.yaml` is the only exposure source of truth. See
[`examples/expose.yaml`](examples/expose.yaml).
