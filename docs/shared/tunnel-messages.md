# Tunnel messages

A provider opens one HTTP/2 `CONNECT /tunnel` stream per registration and keeps
it while it runs. Control frames carry strict JSON `TunnelControl` envelopes. The
same tunnel also carries invitation-relay streams, documented in
[enrollment-messages.md](enrollment-messages.md).

## Envelope

| Field | Meaning |
| --- | --- |
| `type` | `provision`, `revoke`, `cache_update`, or `host_observed`. |
| `provision` | `LighthouseConfig`, when `type` is `provision`. |
| `revoke` | `{reason}`, when `type` is `revoke`. |
| `cache_update` | `CacheUpdate`, when `type` is `cache_update`. |
| `observed` | `[]HostObservation`, when `type` is `host_observed`. |

Every control exchange is answered with a `ProvisionResult`
(`{ok, message, underlay, udp_port}`). A `false` `ok` carries the reason in
`message`; there is no error-code envelope on this path.

## Selecting the binding

The CONNECT request names the network in the `X-Friendsnet-Network` header,
because HTTP/2 CONNECT cannot carry a query string. The lighthouse matches the
peer certificate fingerprint and that network to one binding.

- A missing header is accepted only when exactly one binding matches the
  certificate. More than one match is refused with `400` and a message naming
  the header.
- A network that does not belong to the certificate's bindings is refused with
  `403`.
- A certificate with no binding is refused with `403`.

## `provision`

The provider sends the lighthouse's typed configuration:

| Field | Meaning |
| --- | --- |
| `api_version` | `"1"`. |
| `network_id`, `network_name`, `provider_id`, `provider_name` | Identity. |
| `groups_catalog`, `groups` | Catalog and the lighthouse's own groups. |
| `overlay_ips` | The lighthouse's overlay addresses. |
| `underlay` | Public UDP address. |
| `listen_port` | The UDP port allocated at claim time. |
| `ca_cert_pem` | Trust bundle. |
| `blocklist` | Revoked certificate fingerprints. |
| `cert_pem` | The lighthouse's Nebula certificate. |
| `lighthouses` | Static host map including this lighthouse. |
| `transfer_endpoints` | Advertised host-facing endpoints. |

The lighthouse validates that the payload's provider and network match the
binding, the API version is `1`, the listen port is in range and **equals the
binding's allocated UDP port**, the underlay and overlay addresses are present,
and the certificate is not a CA, is signed by one of the supplied CAs, and has
every address inside a CA-permitted prefix. Empty blocklist entries are rejected.

It then renders its own Nebula configuration with `am_lighthouse: true`, TUN
disabled, and a default-deny firewall that permits outbound traffic and inbound
ICMP only. Provider-supplied firewall, paths, DNS, hooks, or unsafe routes are
not part of the payload and cannot be added.

The staged files and final `config.yml` are written atomically under
`nebula/<binding>/`; a failed validation keeps the previous configuration and
returns `ok:false`. On success the binding is marked provisioned and the result
carries the current `underlay` and `udp_port`, letting the provider refresh its
registration when the lighthouse's address changed.

## `revoke`

The provider or the lighthouse operator can close one binding. The control
message carries an optional reason. The lighthouse answers first, then stops the
binding's Nebula process, closes its transfer listener, drops its tunnel, and
removes the binding. It never mints a replacement claim code. The provider
removes only that registration and stops advertising its endpoint.

## `cache_update`

| Field | Meaning |
| --- | --- |
| `revision` | The network revision this update was built at. |
| `mode` | `delta` or `snapshot`. |
| `hosts_put` | Host entries to insert or replace, keyed by `device_key`. |
| `hosts_delete` | Device keys whose entries must be removed. |
| `invites_put` | `{token_hash, expires_at}` records to insert or replace. |
| `invites_delete` | Token hashes to remove. |

- **`delta`** applies the puts and deletes incrementally. It is used after any
  state or lifecycle change.
- **`snapshot`** replaces the binding's host and invite tables with the update's
  contents. The provider sends one immediately after provisioning on every
  tunnel connection, so a missed delta or a lighthouse restart converges.

An update is applied atomically to the binding that owns the tunnel, after the
provider and network checks. Ordering rules:

- An update with a lower revision than the binding's cache is ignored.
- An update at the same revision is accepted when it is consistent.
- An update at the same revision carrying a different `state_id` for the same
  device rejects the whole update.

Entries, invites, observations, and revision counters never cross bindings. The
lighthouse stores no history beyond the latest entry per device key and one
observation per host.

## `host_observed`

The lighthouse reports activity as a list of observations:

```json
{"device_key": "base64 Ed25519 key", "host_id": "host_...", "revision": 42, "seen_at": "2026-12-14T10:00:00Z"}
```

It reports one latest observation per host, batched while the provider is
disconnected and delivered on reconnect. The provider applies an observation only
when the host exists, belongs to the tunnel's network, is not revoked, and its
device key matches. Nothing else is reported: no Nebula instance state, handshake
details, or agent health payload.
