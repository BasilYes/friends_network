# `tunnel` — provider control stream

Owner: fnl
Callers: fnd
Processes: processes/state-publication.md, processes/renewal.md, processes/revocation.md, processes/ca-rotation.md, processes/activity-reporting.md

Each provider registration has one long-lived HTTP/2 `CONNECT /tunnel` stream to
the lighthouse claim listener. The provider opens it outbound; the lighthouse
never dials a provider. The stream carries typed control messages and the
lighthouse-to-provider invitation relay.

## Transport and admission

- `CONNECT /tunnel` over TLS 1.3 on the claim listener, with a provider client
  certificate.
- Missing certificate is `401`; a non-`CONNECT` request on this path is not
  handled here.
- The lighthouse computes the peer certificate's SPKI fingerprint and resolves
  the target binding:
  1. With the `X-Friendsnet-Network` header, the binding must have both that
     fingerprint and that network ID.
  2. Without the header, the request is accepted only when exactly one binding
     matches the fingerprint. Zero matches is `403` ("provider is not
     enrolled"); more than one is `400` and names the required header.
  3. A header naming a network that is not bound to this certificate is `403`.
- On success the lighthouse answers `200` and switches to full-duplex framing
  ([`../../../shared/framing.md`](../../../shared/framing.md)).

HTTP/2 CONNECT cannot carry a query string, which is why the network selector is
a header. A `network_id` query parameter is also read as a fallback.

## Control messages

Payloads are documented in
[`../../../shared/tunnel-messages.md`](../../../shared/tunnel-messages.md). The tunnel
handler applies:

- **`provision`** — validates identity, certificate, addresses, and blocklist,
  renders the lighthouse's own default-deny Nebula configuration, writes it
  atomically under `nebula/<binding>/`, and starts or reloads the binding's Nebula
  process. The provider's `listen_port` must equal the binding's allocated UDP
  port; a mismatch is rejected without changing the running configuration.
- **`cache_update`** — atomically applies a `delta` or `snapshot` to this
  binding's host and invite tables. Older revisions are ignored; an equal
  revision with a different `state_id` rejects the entire update.
- **`revoke`** — answers first, then stops the binding's Nebula process, closes
  its transfer listener, drops its tunnel, and removes the binding.
- **`host_observed`** (lighthouse → provider) — carries the latest fetch
  observation per host. It is sent over the same tunnel but processed by the
  provider, not the lighthouse.

## Streams inside the tunnel

The lighthouse opens a stream when a host enrolls and copies two blobs through
it: the host's acceptance and the provider's reply. It never parses either. See
[transfer.md](transfer.md) and
[`../../../shared/enrollment-messages.md`](../../../shared/enrollment-messages.md).

## Reconnection behavior

- A new tunnel for a binding replaces the previous one; the lighthouse keeps the
  old tunnel alive for five seconds so a short-lived CLI process that opened its
  own tunnel does not leave the provider briefly unreachable.
- On every connection the provider sends `provision` and then a full `snapshot`,
  which converges the cache after a missed delta or a lighthouse restart.
- A disconnected tunnel does not stop host state serving: the cache is
  latest-only and survives provider outages. Enrollment is refused with
  `unavailable` while no tunnel is connected, and the invite is not consumed.
- The provider limits itself to one tunnel per registration and reconnects with
  exponential backoff capped at 30 seconds.
